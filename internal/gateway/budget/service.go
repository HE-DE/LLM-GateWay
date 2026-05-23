package budget

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"

	"github.com/company/llm-gateway/internal/db"
	"github.com/company/llm-gateway/internal/repo"
)

var ErrBudgetExceeded = errors.New("budget exceeded")

type redisClient interface {
	Eval(ctx context.Context, script string, keys []string, args ...interface{}) *redis.Cmd
	HGetAll(ctx context.Context, key string) *redis.MapStringStringCmd
	Expire(ctx context.Context, key string, expiration time.Duration) *redis.BoolCmd
}

type ReservationStore interface {
	CreateBudgetReservation(ctx context.Context, arg db.CreateBudgetReservationParams) (db.BudgetReservation, error)
	GetBudgetReservation(ctx context.Context, requestID string) (db.BudgetReservation, error)
	FinalizeBudgetReservation(ctx context.Context, arg db.FinalizeBudgetReservationParams) error
	CancelBudgetReservation(ctx context.Context, requestID string) error
}

type Service struct {
	store ReservationStore
	redis redisClient
	now   func() time.Time
}

type ReserveInput struct {
	RequestID           string
	KeyID               uuid.UUID
	UserID              uuid.UUID
	EstimatedTokens     int64
	EstimatedCostMicros int64
	Policies            []PolicyReservation
}

type PolicyReservation struct {
	PolicyID            uuid.UUID
	PeriodKey           string
	LimitTokens         int64
	LimitCostMicros     int64
	EstimatedTokens     int64
	EstimatedCostMicros int64
}

type reservationDetail struct {
	PolicyID            string `json:"policy_id"`
	PeriodKey           string `json:"period_key"`
	LimitTokens         int64  `json:"limit_tokens"`
	LimitCostMicros     int64  `json:"limit_cost_micros"`
	EstimatedTokens     int64  `json:"estimated_tokens"`
	EstimatedCostMicros int64  `json:"estimated_cost_micros"`
}

func NewService(store ReservationStore, redisClient redisClient, now time.Time) *Service {
	return &Service{
		store: store,
		redis: redisClient,
		now: func() time.Time {
			return now
		},
	}
}

func NewRuntimeService(store ReservationStore, redisClient redisClient) *Service {
	return &Service{
		store: store,
		redis: redisClient,
		now:   time.Now,
	}
}

func PeriodKey(budgetType string, at time.Time) string {
	switch budgetType {
	case "daily":
		return at.Format("20060102")
	case "monthly":
		return at.Format("200601")
	case "yearly":
		return at.Format("2006")
	default:
		return "total"
	}
}

func (s *Service) Reserve(ctx context.Context, input ReserveInput) (db.BudgetReservation, error) {
	existing, err := s.store.GetBudgetReservation(ctx, input.RequestID)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return db.BudgetReservation{}, err
	}

	details := makeDetails(input.Policies)
	detailsJSON, err := json.Marshal(details)
	if err != nil {
		return db.BudgetReservation{}, err
	}
	if len(details) > 0 {
		result, err := s.redis.Eval(ctx, reserveScript, []string{requestKey(input.RequestID)}, string(detailsJSON), int(ttlFor(s.now()).Seconds())).Int64()
		if err != nil {
			return db.BudgetReservation{}, err
		}
		if result != 1 {
			return db.BudgetReservation{}, ErrBudgetExceeded
		}
	}
	reservation, err := s.store.CreateBudgetReservation(ctx, db.CreateBudgetReservationParams{
		RequestID:           input.RequestID,
		KeyID:               repo.ToPgUUID(input.KeyID),
		UserID:              repo.ToPgUUID(input.UserID),
		Reservations:        detailsJSON,
		EstimatedTokens:     input.EstimatedTokens,
		EstimatedCostMicros: input.EstimatedCostMicros,
	})
	if err != nil {
		if len(details) > 0 {
			_ = s.redis.Eval(ctx, cancelScript, []string{requestKey(input.RequestID)}, string(detailsJSON)).Err()
		}
		return db.BudgetReservation{}, err
	}
	return reservation, nil
}

func (s *Service) Finalize(ctx context.Context, requestID string, actualTokens int64, actualCostMicros int64) error {
	reservation, err := s.store.GetBudgetReservation(ctx, requestID)
	if err != nil {
		return err
	}
	if reservation.Status != "reserved" {
		return nil
	}
	if len(reservation.Reservations) > 0 {
		if _, err := s.redis.Eval(ctx, finalizeScript, []string{requestKey(requestID)}, string(reservation.Reservations), actualTokens, actualCostMicros, int(ttlFor(s.now()).Seconds())).Int64(); err != nil {
			return err
		}
	}
	actualTokensPtr := actualTokens
	actualCostPtr := actualCostMicros
	return s.store.FinalizeBudgetReservation(ctx, db.FinalizeBudgetReservationParams{
		RequestID:        requestID,
		ActualTokens:     &actualTokensPtr,
		ActualCostMicros: &actualCostPtr,
	})
}

func (s *Service) Cancel(ctx context.Context, requestID string) error {
	reservation, err := s.store.GetBudgetReservation(ctx, requestID)
	if err != nil {
		return err
	}
	if reservation.Status != "reserved" {
		return nil
	}
	if len(reservation.Reservations) > 0 {
		if _, err := s.redis.Eval(ctx, cancelScript, []string{requestKey(requestID)}, string(reservation.Reservations)).Int64(); err != nil {
			return err
		}
	}
	return s.store.CancelBudgetReservation(ctx, requestID)
}

func makeDetails(policies []PolicyReservation) []reservationDetail {
	details := make([]reservationDetail, 0, len(policies))
	for _, policy := range policies {
		details = append(details, reservationDetail{
			PolicyID:            policy.PolicyID.String(),
			PeriodKey:           policy.PeriodKey,
			LimitTokens:         policy.LimitTokens,
			LimitCostMicros:     policy.LimitCostMicros,
			EstimatedTokens:     policy.EstimatedTokens,
			EstimatedCostMicros: policy.EstimatedCostMicros,
		})
	}
	return details
}

func requestKey(requestID string) string {
	return "budget:req:" + requestID
}

func budgetKey(policyID any, periodKey string, field string) string {
	return fmt.Sprintf("budget:%s:%s:%s", fmt.Sprint(policyID), periodKey, field)
}

func ttlFor(now time.Time) time.Duration {
	endOfDay := time.Date(now.Year(), now.Month(), now.Day()+3, 0, 0, 0, 0, now.Location())
	return endOfDay.Sub(now)
}

func pgUUIDValue(id uuid.UUID) pgtype.UUID {
	return repo.ToPgUUID(id)
}

var _ = pgUUIDValue
