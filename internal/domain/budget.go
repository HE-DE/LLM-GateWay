package domain

import (
	"time"

	"github.com/google/uuid"
)

type BudgetTargetType string

const (
	BudgetTargetKey        BudgetTargetType = "key"
	BudgetTargetUser       BudgetTargetType = "user"
	BudgetTargetDepartment BudgetTargetType = "department"
	BudgetTargetProject    BudgetTargetType = "project"
	BudgetTargetModel      BudgetTargetType = "model"
	BudgetTargetGlobal     BudgetTargetType = "global"
)

type BudgetType string

const (
	BudgetDaily   BudgetType = "daily"
	BudgetMonthly BudgetType = "monthly"
	BudgetYearly  BudgetType = "yearly"
	BudgetTotal   BudgetType = "total"
)

type BudgetExceedAction string

const (
	BudgetExceedBlock      BudgetExceedAction = "block"
	BudgetExceedAlertOnly  BudgetExceedAction = "alert_only"
	BudgetExceedReduceRate BudgetExceedAction = "reduce_rate"
)

type BudgetPolicy struct {
	ID             uuid.UUID          `json:"id"`
	Name           string             `json:"name"`
	TargetType     BudgetTargetType   `json:"target_type"`
	TargetID       *uuid.UUID         `json:"target_id"`
	BudgetType     BudgetType         `json:"budget_type"`
	LimitCurrency  *float64           `json:"limit_currency"`
	LimitTokens    *int64             `json:"limit_tokens"`
	ActionOnExceed BudgetExceedAction `json:"action_on_exceed"`
	IsActive       bool               `json:"is_active"`
	CreatedAt      time.Time          `json:"created_at"`
	UpdatedAt      time.Time          `json:"updated_at"`
}
