package transcript

import (
	"context"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// translationLoop scans pending segments on the configured interval. Translation runs
// outside the call goroutine and never touches the original text or call state.
func (s *Service) translationLoop(ctx context.Context) {
	ticker := time.NewTicker(s.Config.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if n, err := s.RunTranslationOnce(ctx); err != nil && ctx.Err() == nil {
				s.Log.Warn("transcript: translation scan failed", "count", n)
			}
		}
	}
}

// RunTranslationOnce claims one bounded batch of pending segments, translates them and
// records the durable ready/failed state. Tests drive it directly; the worker loop calls
// it on its interval.
func (s *Service) RunTranslationOnce(ctx context.Context) (int, error) {
	if s == nil || s.Store == nil || s.Translator == nil || !s.active() {
		return 0, nil
	}
	s.initOnce.Do(s.ensure)
	now := s.now()
	claimed, err := s.Store.ClaimPendingTranslations(ctx, now, now.Add(s.Config.TranslationLease),
		s.Config.WorkerID, translationBatchSize)
	if err != nil {
		return 0, err
	}
	if s.Metrics != nil {
		var oldest float64
		for _, seg := range claimed {
			at := seg.OccurredAt
			if at.IsZero() {
				at = seg.CreatedAt
			}
			if age := now.Sub(at).Seconds(); age > oldest {
				oldest = age
			}
		}
		s.Metrics.Set("insteadly_translation_pending_age_seconds", nil, oldest)
	}
	processed := 0
	for _, seg := range claimed {
		if err := ctx.Err(); err != nil {
			return processed, err
		}
		processed++
		// A crash after the last allowed claim leaves a pending row with attempts at the
		// bound. Do not call the provider again; let the durable failure transition land.
		if seg.TranslationAttempts > s.Config.MaxTranslationAttempts {
			s.Log.Warn("transcript: translation attempt failed", "segment_id", seg.ID, "attempts", seg.TranslationAttempts)
			s.failTranslation(ctx, seg, now)
			continue
		}
		translateCtx, cancel := context.WithTimeout(ctx, s.Config.TranslatorTimeout)
		result, terr := s.Translator.Translate(translateCtx, ports.TranslateInput{
			Text:           seg.OriginalText,
			SourceLanguage: seg.OriginalLanguage,
			TargetLanguage: seg.TargetLanguage,
		})
		cancel()
		if terr != nil {
			s.Log.Warn("transcript: translation attempt failed", "segment_id", seg.ID, "attempts", seg.TranslationAttempts)
			s.failTranslation(ctx, seg, s.now())
			continue
		}
		translated := strings.TrimSpace(result.Text)
		if translated == "" {
			s.Log.Warn("transcript: translation attempt failed", "segment_id", seg.ID, "attempts", seg.TranslationAttempts)
			s.failTranslation(ctx, seg, s.now())
			continue
		}
		unlockPublish := s.publishGates.lock(seg.RequestID)
		updated, cerr := s.Store.CompleteTranslation(ctx, seg.ID, seg.UserID, s.Config.WorkerID,
			translated, seg.TargetLanguage, s.now())
		if cerr != nil {
			unlockPublish()
			s.Log.Warn("transcript: translation complete failed", "segment_id", seg.ID)
			continue
		}
		s.publishTranslation(updated, s.now())
		unlockPublish()
	}
	return processed, nil
}

func (s *Service) failTranslation(ctx context.Context, seg domain.TranscriptSegment, now time.Time) {
	unlockPublish := s.publishGates.lock(seg.RequestID)
	updated, err := s.Store.FailTranslation(ctx, seg.ID, seg.UserID, s.Config.WorkerID,
		now, s.Config.MaxTranslationAttempts, s.Config.TranslationBackoff)
	if err != nil {
		unlockPublish()
		s.Log.Warn("transcript: translation failure record failed", "segment_id", seg.ID)
		return
	}
	s.publishTranslation(updated, now)
	unlockPublish()
}
