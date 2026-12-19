package postgres

import (
	"context"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// attemptEngineStore projects call_attempts rows into the existing engine DTO. It is
// the only place an attempt ID is converted to an OrderID, and it never touches the
// legacy orders table.
type attemptEngineStore struct{ store *Store }

var _ ports.CallAttemptStore = (*attemptEngineStore)(nil)

func (e *attemptEngineStore) GetAttempt(ctx context.Context, id domain.CallID) (domain.CallAttempt, error) {
	return e.store.GetAttempt(ctx, id)
}

func (e *attemptEngineStore) UpdateAttempt(ctx context.Context, id domain.CallID, fn func(*domain.CallAttempt) error) (domain.CallAttempt, error) {
	return e.store.UpdateAttempt(ctx, id, fn)
}

func (e *attemptEngineStore) Create(context.Context, domain.Order) (domain.Order, error) {
	return domain.Order{}, ports.ErrNotImplemented
}

func (e *attemptEngineStore) List(context.Context) ([]domain.Order, error) {
	return nil, ports.ErrNotImplemented
}

func (e *attemptEngineStore) Get(ctx context.Context, id domain.OrderID) (domain.Order, error) {
	return e.store.projectAttempt(ctx, domain.CallID(id))
}

func (e *attemptEngineStore) Update(ctx context.Context, id domain.OrderID, fn func(*domain.Order) error) (domain.Order, error) {
	order, err := e.store.projectAttempt(ctx, domain.CallID(id))
	if err != nil {
		return domain.Order{}, err
	}
	if err := fn(&order); err != nil {
		return domain.Order{}, err
	}
	callID := domain.CallID(id)
	_, err = e.store.UpdateAttempt(ctx, callID, func(a *domain.CallAttempt) error {
		switch order.Status {
		case domain.OrderDialing:
			a.Status = domain.AttemptDialing
		case domain.OrderRinging:
			a.Status = domain.AttemptRinging
		case domain.OrderInCall:
			a.Status = domain.AttemptInCall
		case domain.OrderFinished:
			a.Status = domain.AttemptFinished
			if order.Outcome != nil {
				out := *order.Outcome
				a.Outcome = &out
			}
		}
		if order.Patient.FullName != "" || order.Patient.Phone != "" || order.Patient.BirthDate != "" ||
			order.Patient.InsuranceNumber != "" || order.Patient.Reason != "" {
			if a.Captured == nil {
				a.Captured = map[string]string{}
			}
			for key, value := range map[string]string{
				"full_name": order.Patient.FullName, "phone": order.Patient.Phone,
				"birth_date": order.Patient.BirthDate, "insurance_number": order.Patient.InsuranceNumber,
				"reason": order.Patient.Reason,
			} {
				if value != "" {
					a.Captured[key] = value
				}
			}
		}
		return nil
	})
	if err != nil {
		return domain.Order{}, err
	}
	return e.store.projectAttempt(ctx, callID)
}

func (s *Store) projectAttempt(ctx context.Context, id domain.CallID) (domain.Order, error) {
	attempt, err := s.GetAttempt(ctx, id)
	if err != nil {
		return domain.Order{}, err
	}
	req, err := s.GetCallRequest(ctx, attempt.UserID, attempt.RequestID)
	if err != nil {
		return domain.Order{}, err
	}
	card, err := s.GetCallCard(ctx, attempt.UserID, req.CardID)
	if err != nil {
		return domain.Order{}, err
	}
	user, err := s.GetUser(ctx, attempt.UserID)
	if err != nil {
		return domain.Order{}, err
	}
	order := domain.Order{
		ID:        domain.OrderID(attempt.ID),
		Clinic:    domain.Clinic{Name: attempt.DialPractice.Name, Phone: attempt.DialPractice.PhoneE164},
		Patient:   domain.Patient{FullName: card.Patient.FullName, Phone: user.PhoneNumber, Reason: card.Reason},
		Outcome:   attempt.Outcome,
		Attempts:  req.Attempts,
		CreatedAt: attempt.CreatedAt,
		UpdatedAt: attempt.UpdatedAt,
	}
	if card.Patient.DateOfBirth != nil {
		order.Patient.BirthDate = *card.Patient.DateOfBirth
	}
	if captured := attempt.Captured; captured != nil {
		if v := captured["full_name"]; v != "" {
			order.Patient.FullName = v
		}
		if v := captured["phone"]; v != "" {
			order.Patient.Phone = v
		}
		if v := captured["birth_date"]; v != "" {
			order.Patient.BirthDate = v
		}
		if v := captured["insurance_number"]; v != "" {
			order.Patient.InsuranceNumber = v
		}
		if v := captured["reason"]; v != "" {
			order.Patient.Reason = v
		}
	}
	switch attempt.Status {
	case domain.AttemptPreparing, domain.AttemptScheduled:
		order.Status = domain.OrderScheduled
	case domain.AttemptDialing:
		order.Status = domain.OrderDialing
	case domain.AttemptRinging:
		order.Status = domain.OrderRinging
	case domain.AttemptInCall:
		order.Status = domain.OrderInCall
	case domain.AttemptFinished:
		order.Status = domain.OrderFinished
	default:
		order.Status = domain.OrderScheduled
	}
	tz := attempt.DialPractice.OpeningHours.Timezone
	if tz == "" {
		tz = "Europe/Vienna"
	}
	marketTZ := attempt.MarketTimezone
	if marketTZ == "" {
		marketTZ = tz
	}
	order.Brief = &domain.CallBrief{
		CallLanguage:         req.CallLanguage,
		LanguagePack:         attempt.LanguagePack,
		STTLanguage:          attempt.STTLanguage,
		TTSVoice:             attempt.TTSVoice,
		PracticeTimezone:     tz,
		MarketTimezone:       marketTZ,
		PreferredDays:        append([]string(nil), card.Preferences.PreferredDays...),
		PreferredTimeWindows: append([]domain.TimeWindow(nil), card.Preferences.PreferredTimeWindows...),
		Exclusions:           card.Preferences.Exclusions,
		Notes:                card.Preferences.Notes,
		Requester:            card.Requester,
	}
	return order, nil
}
