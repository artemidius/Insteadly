//go:build postgres

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	pgstore "github.com/artemidius/insteadly/internal/adapters/storage/postgres"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type stage4bSeed struct {
	store     *pgstore.Store
	user      domain.User
	requestID domain.CallRequestID
	callID    domain.CallID
	candidate string
}

func seedStage4B(t *testing.T) stage4bSeed {
	t.Helper()
	store := newTestStore(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("pgx.Connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	suffix := time.Now().UnixNano()
	practiceID := fmt.Sprintf("stage4b-practice-%d", suffix)
	cardID := fmt.Sprintf("stage4b-card-%d", suffix)
	requestID := fmt.Sprintf("stage4b-request-%d", suffix)
	now := time.Now().UTC()
	user, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: fmt.Sprintf("stage4b-uid-%d", suffix), Email: fmt.Sprintf("stage4b-%d@example.test", suffix),
		EmailVerified: true, PhoneNumber: "+99900000000", PhoneVerified: true, PhoneVerifiedAt: &now,
	})
	if err != nil {
		t.Fatalf("UpsertFirebaseUser: %v", err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO directory_practices
		(id, market_id, name, phone_e164, address_line1, postal_code, city, country_code, languages,
		 specialty_codes, opening_hours, source_name, source_url, source_license, last_verified_at,
		 verification_status, is_synthetic, version, created_at, updated_at)
		VALUES ($1,'at-vienna','Synthetic Practice One','+99900000001','1 Synthetic Street','1010','Test City','AT',
		 ARRAY['de','en'], ARRAY['general_medicine'], $2::jsonb, 'Synthetic test directory fixture',
		 'https://example.invalid/synthetic-directory','Test fixture only', $3, 'verified', false, 1, $3, $3)`,
		practiceID, `{"timezone":"Europe/Vienna","days":[{"day":1,"ranges":[{"open":"09:00","close":"12:00"}]}]}`, now); err != nil {
		t.Fatalf("insert practice: %v", err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO call_cards
		(id,user_id,market_id,locale,status,revision,target_mode,target_practice_id,target_max_credit_spend,card,confirmed_at,created_at,updated_at)
		VALUES ($1,$2,'at-vienna','en','confirmed',1,'specific_practice',$3,1,'{}',$4,$4,$4)`,
		cardID, string(user.ID), practiceID, now); err != nil {
		t.Fatalf("insert card: %v", err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO call_requests
		(id,card_id,user_id,market_id,locale,target_mode,target_practice_id,target_max_credit_spend,
		 call_language,authorization_attested,authorized_at,status,confirmed_at,created_at,updated_at)
		VALUES ($1,$2,$3,'at-vienna','en','specific_practice',$4,1,'de',true,$5,'confirmed',$5,$5,$5)`,
		requestID, cardID, string(user.ID), practiceID, now); err != nil {
		t.Fatalf("insert request: %v", err)
	}
	snapshot, err := json.Marshal(domain.Practice{
		ID: domain.PracticeID(practiceID), MarketID: "at-vienna", Name: "Synthetic Practice One",
		PhoneE164: "+99900000001",
		OpeningHours: domain.OpeningHours{Timezone: "Europe/Vienna", Days: []domain.OpeningDay{
			{Day: 1, Ranges: []domain.OpeningRange{{Open: "09:00", Close: "12:00"}}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	candidateID := domain.NewCallRequestCandidateID()
	if _, err := conn.Exec(ctx, `INSERT INTO call_request_candidates
		(id,request_id,practice_id,practice_snapshot,status,position,attempt_count,created_at)
		VALUES ($1,$2,$3,$4,'selected',1,0,$5)`, candidateID, requestID, practiceID, snapshot, now); err != nil {
		t.Fatalf("insert candidate: %v", err)
	}
	attemptID := domain.NewCallID()
	if _, err := store.CallStore().CreateAttempt(ctx, domain.CallAttempt{
		ID: attemptID, RequestID: domain.CallRequestID(requestID), UserID: user.ID,
		CandidateID: candidateID, PracticeID: domain.PracticeID(practiceID), AttemptNumber: 1,
		Status: domain.AttemptPreparing, DialPractice: domain.Practice{
			ID: domain.PracticeID(practiceID), MarketID: "at-vienna", Name: "Synthetic Practice One",
			PhoneE164: "+99900000001", OpeningHours: domain.OpeningHours{Timezone: "Europe/Vienna"},
		},
		LanguagePack: "de", STTLanguage: "de-AT", MarketTimezone: "Europe/Vienna",
	}); err != nil {
		t.Fatalf("CreateAttempt: %v", err)
	}
	return stage4bSeed{store: store, user: user, requestID: domain.CallRequestID(requestID), callID: attemptID, candidate: candidateID}
}

func appendStage4BSegment(t *testing.T, seed stage4bSeed, text string, state domain.TranslationState, retention *time.Time, now time.Time) domain.TranscriptSegment {
	t.Helper()
	seg, err := seed.store.TranscriptStore().AppendTranscriptSegment(context.Background(), ports.TranscriptAppend{
		RequestID: seed.requestID, CallID: seed.callID, UserID: seed.user.ID,
		Speaker: domain.SpeakerAssistant, OriginalText: text, OriginalLanguage: "de",
		TargetLanguage: "en", TranslationState: state, OccurredAt: now,
		RetentionExpiresAt: retention, Now: now,
	})
	if err != nil {
		t.Fatalf("AppendTranscriptSegment: %v", err)
	}
	return seg
}

func TestStage4BMigrationAppliedSetAndTranscriptConstraints(t *testing.T) {
	newTestStore(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("pgx.Connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	rows, err := conn.Query(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatal(err)
	}
	var versions []int
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			t.Fatal(err)
		}
		versions = append(versions, version)
	}
	rows.Close()
	if want := []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}; !reflect.DeepEqual(versions, want) {
		t.Fatalf("schema_migrations = %v, want %v (version 3 remains absent)", versions, want)
	}
	for _, version := range versions {
		if version == 3 {
			t.Fatal("version 3 unexpectedly applied")
		}
	}
	var tableExists, columnExists bool
	if err := conn.QueryRow(ctx, `SELECT to_regclass('transcript_segments') IS NOT NULL`).Scan(&tableExists); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_name='call_attempts' AND column_name='transcript_incomplete')`).Scan(&columnExists); err != nil {
		t.Fatal(err)
	}
	if !tableExists || !columnExists {
		t.Fatalf("transcript table=%v call_attempts.transcript_incomplete=%v", tableExists, columnExists)
	}
	var forbidden int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_name='transcript_segments'
		  AND (column_name ILIKE '%audio%' OR column_name ILIKE '%blob%' OR column_name ILIKE '%prompt%' OR column_name ILIKE '%tool%')`).Scan(&forbidden); err != nil {
		t.Fatal(err)
	}
	if forbidden != 0 {
		t.Fatalf("transcript_segments has %d audio/blob/prompt/tool columns", forbidden)
	}

	seed := seedStage4B(t)
	now := time.Now().UTC()
	seg := appendStage4BSegment(t, seed, "Guten Tag.", domain.TranslationUnavailable, nil, now)
	// Explicit duplicate (request_id, seq) is rejected by the unique constraint.
	_, err = conn.Exec(ctx, `INSERT INTO transcript_segments
		(id,request_id,call_id,user_id,seq,speaker,original_text,original_language,target_language,
		 translation_state,occurred_at,created_at)
		VALUES ($1,$2,$3,$4,$5,'assistant','dup','de','en','unavailable',$6,$6)`,
		"duplicate-"+seg.ID, string(seed.requestID), string(seed.callID), string(seed.user.ID), seg.Seq, now)
	if err == nil || !strings.Contains(err.Error(), "transcript_segments_request_seq_unique") {
		t.Fatalf("duplicate seq err = %v", err)
	}
	for _, bad := range []struct {
		name, sql string
		args      []any
	}{
		{"bad speaker", `INSERT INTO transcript_segments
			(id,request_id,call_id,user_id,seq,speaker,original_text,original_language,target_language,translation_state,occurred_at,created_at)
			VALUES ($1,$2,$3,$4,$5,'doctor','x','de','en','unavailable',$6,$6)`,
			[]any{"bad-speaker-" + seg.ID, string(seed.requestID), string(seed.callID), string(seed.user.ID), seg.Seq + 1, now}},
		{"bad state", `INSERT INTO transcript_segments
			(id,request_id,call_id,user_id,seq,speaker,original_text,original_language,target_language,translation_state,occurred_at,created_at)
			VALUES ($1,$2,$3,$4,$5,'assistant','x','de','en','translated',$6,$6)`,
			[]any{"bad-state-" + seg.ID, string(seed.requestID), string(seed.callID), string(seed.user.ID), seg.Seq + 2, now}},
		{"zero seq", `INSERT INTO transcript_segments
			(id,request_id,call_id,user_id,seq,speaker,original_text,original_language,target_language,translation_state,occurred_at,created_at)
			VALUES ($1,$2,$3,$4,$5,'assistant','x','de','en','unavailable',$6,$6)`,
			[]any{"zero-seq-" + seg.ID, string(seed.requestID), string(seed.callID), string(seed.user.ID), 0, now}},
	} {
		if _, err := conn.Exec(ctx, bad.sql, bad.args...); err == nil {
			t.Errorf("%s: constraint did not reject", bad.name)
		}
	}
}

func TestStage4BTranscriptStoreOwnerSequenceLeaseRetentionRoundTrip(t *testing.T) {
	seed := seedStage4B(t)
	ctx := context.Background()
	store := seed.store
	now := time.Now().UTC()
	expires := now.Add(time.Hour)
	first := appendStage4BSegment(t, seed, "Guten Tag.", domain.TranslationPending, &expires, now)
	second := appendStage4BSegment(t, seed, "Einen Termin bitte.", domain.TranslationPending, &expires, now.Add(time.Second))
	if first.Seq != 1 || second.Seq != 2 {
		t.Fatalf("seq = %d,%d", first.Seq, second.Seq)
	}
	list, err := store.TranscriptStore().ListTranscriptSegments(ctx, seed.user.ID, seed.requestID, now)
	if err != nil || len(list) != 2 || list[0].Seq != 1 || list[1].Seq != 2 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if list[0].TargetLanguage != "en" || list[0].OriginalLanguage != "de" {
		t.Fatalf("languages not round-tripped: %+v", list[0])
	}
	if _, err := store.TranscriptStore().GetTranscriptRequest(ctx, "other-user", seed.requestID); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("cross-owner request err = %v", err)
	}
	if _, err := store.TranscriptStore().GetTranscriptCallContext(ctx, "legacy-order"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("legacy call context err = %v", err)
	}
	callCtx, err := store.TranscriptStore().GetTranscriptCallContext(ctx, seed.callID)
	if err != nil || callCtx.Request.ID != seed.requestID || callCtx.Request.Locale != "en" || callCtx.Request.CallLanguage != "de" {
		t.Fatalf("call context = %+v, %v", callCtx, err)
	}
	// Expired rows are hidden by the read filter without deleting anything.
	if expired, err := store.TranscriptStore().ListTranscriptSegments(ctx, seed.user.ID, seed.requestID, now.Add(2*time.Hour)); err != nil || len(expired) != 0 {
		t.Fatalf("expired list = %+v, %v", expired, err)
	}

	claimed, err := store.TranscriptStore().ClaimPendingTranslations(ctx, now, now.Add(time.Minute), "worker-a", 10)
	if err != nil || len(claimed) != 2 {
		t.Fatalf("claim = %+v, %v", claimed, err)
	}
	if again, err := store.TranscriptStore().ClaimPendingTranslations(ctx, now, now.Add(time.Minute), "worker-b", 10); err != nil || len(again) != 0 {
		t.Fatalf("leased claim = %+v, %v", again, err)
	}
	if _, err := store.TranscriptStore().CompleteTranslation(ctx, first.ID, seed.user.ID, "worker-b", "x", "en", now); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("wrong-lease complete err = %v", err)
	}
	ready, err := store.TranscriptStore().CompleteTranslation(ctx, first.ID, seed.user.ID, "worker-a", "Good day.", "en", now)
	if err != nil {
		t.Fatal(err)
	}
	if ready.TranslationState != domain.TranslationReady || ready.TranslatedText == nil || *ready.TranslatedText != "Good day." ||
		ready.TranslatedLanguage == nil || *ready.TranslatedLanguage != "en" || ready.OriginalText != "Guten Tag." {
		t.Fatalf("ready = %+v", ready)
	}
	retry, err := store.TranscriptStore().FailTranslation(ctx, second.ID, seed.user.ID, "worker-a", now, 2, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if retry.TranslationState != domain.TranslationPending || retry.TranslationLeaseUntil == nil ||
		!retry.TranslationLeaseUntil.Equal(now.Add(time.Minute)) {
		t.Fatalf("retry = %+v", retry)
	}
	if none, err := store.TranscriptStore().ClaimPendingTranslations(ctx, now, now.Add(time.Minute), "worker-b", 10); err != nil || len(none) != 0 {
		t.Fatalf("claim inside backoff = %+v, %v", none, err)
	}
	later := now.Add(2 * time.Minute)
	if claimed2, err := store.TranscriptStore().ClaimPendingTranslations(ctx, later, later.Add(time.Minute), "worker-b", 10); err != nil || len(claimed2) != 1 {
		t.Fatalf("claim after backoff = %+v, %v", claimed2, err)
	}
	failed, err := store.TranscriptStore().FailTranslation(ctx, second.ID, seed.user.ID, "worker-b", later, 2, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if failed.TranslationState != domain.TranslationFailed || failed.TranslatedText != nil {
		t.Fatalf("failed = %+v", failed)
	}
	if err := store.TranscriptStore().MarkTranscriptIncomplete(ctx, seed.callID, now); err != nil {
		t.Fatal(err)
	}
	calls, err := store.TranscriptStore().ListTranscriptCalls(ctx, seed.user.ID, seed.requestID)
	if err != nil || len(calls) != 1 || !calls[0].TranscriptIncomplete {
		t.Fatalf("calls = %+v, %v", calls, err)
	}
}
