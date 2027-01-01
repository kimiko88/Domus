package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	domain "github.com/domus-hub/domus/internal/domain/medicine"
	"github.com/domus-hub/domus/internal/domain/user"
	"github.com/domus-hub/domus/internal/interfaces/http/middleware"
	"github.com/go-chi/chi/v5"
)

type medicineTherapyRepoStub struct {
	therapy *domain.Therapy
	intake *domain.TherapyIntake
	resolvedStatus string
	resolvedBy string
	resolveCalls int
	inventoryQuantity float64
}

func (s *medicineTherapyRepoStub) ListTherapies(context.Context, string) ([]*domain.Therapy, error) { return []*domain.Therapy{s.therapy}, nil }
func (s *medicineTherapyRepoStub) GetTherapy(_ context.Context, id string) (*domain.Therapy, error) {
	if s.therapy == nil || id != s.therapy.ID { return nil, domain.ErrTherapyNotFound }
	return s.therapy, nil
}
func (s *medicineTherapyRepoStub) SaveTherapy(context.Context, *domain.Therapy) error { return nil }
func (s *medicineTherapyRepoStub) DeleteTherapy(context.Context, string) error { return nil }
func (s *medicineTherapyRepoStub) ListActiveTherapies(context.Context, string) ([]*domain.Therapy, error) { return []*domain.Therapy{s.therapy}, nil }
func (s *medicineTherapyRepoStub) CreateIntakeIfAbsent(context.Context, string, string, string) (*domain.TherapyIntake, bool, error) { return s.intake, false, nil }
func (s *medicineTherapyRepoStub) GetIntake(_ context.Context, id string) (*domain.TherapyIntake, error) {
	if s.intake == nil || id != s.intake.ID { return nil, domain.ErrIntakeNotFound }
	return s.intake, nil
}
func (s *medicineTherapyRepoStub) ListIntakes(context.Context, string) ([]*domain.TherapyIntake, error) { return []*domain.TherapyIntake{s.intake}, nil }
func (s *medicineTherapyRepoStub) ResolveIntake(_ context.Context, id, status, userID string) (*domain.TherapyIntake, error) {
	s.resolveCalls++
	if s.intake == nil || id != s.intake.ID { return nil, domain.ErrIntakeNotFound }
	if s.intake.Status != domain.IntakePending { return s.intake, domain.ErrIntakeAlreadyResolved }
	s.resolvedStatus, s.resolvedBy = status, userID
	s.intake.Status = status
	s.intake.HandledByUserID = userID
	now := time.Now().UTC()
	s.intake.HandledAt = &now
	return s.intake, nil
}

func (s *medicineTherapyRepoStub) ResolveIntakeWithInventory(_ context.Context, therapyID, intakeID, status, userID string, amount float64, unit domain.Unit) (*domain.IntakeInventoryResult, error) {
	s.resolveCalls++
	if s.intake == nil || intakeID != s.intake.ID || s.intake.TherapyID != therapyID {
		return nil, domain.ErrIntakeNotFound
	}
	if s.intake.Status != domain.IntakePending {
		return nil, domain.ErrIntakeAlreadyResolved
	}
	if status == domain.IntakeTaken {
		if amount <= 0 || unit != domain.UnitTablets {
			return nil, domain.ErrDoseUnitMismatch
		}
		if s.inventoryQuantity < amount {
			return nil, domain.ErrInsufficientInventory
		}
		s.inventoryQuantity -= amount
	}
	s.resolvedStatus, s.resolvedBy = status, userID
	s.intake.Status = status
	s.intake.HandledByUserID = userID
	now := time.Now().UTC()
	s.intake.HandledAt = &now
	return &domain.IntakeInventoryResult{
		Intake: s.intake,
		Medicine: &domain.Medicine{ID: "med-1", Quantity: s.inventoryQuantity, Unit: domain.UnitTablets},
	}, nil
}

func medicineActionRequest(userID, action string, repo domain.TherapyRepository) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/medicines/therapies/therapy-1/intakes/intake-1/action",
		strings.NewReader(`{"action":"`+action+`"}`))
	route := chi.NewRouteContext()
	route.URLParams.Add("id", "therapy-1")
	route.URLParams.Add("intakeID", "intake-1")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, route))
	req = req.WithContext(middleware.WithUser(req.Context(), &user.User{ID: userID, Role: user.RoleKid, Enabled: true}))
	recorder := httptest.NewRecorder()
	NewMedicineHandler(nil).WithTherapies(repo, nil).HandleTherapyIntakeAction(recorder, req)
	return recorder
}

func newMedicineTherapyRepoStub() *medicineTherapyRepoStub {
	return &medicineTherapyRepoStub{
		therapy: &domain.Therapy{ID:"therapy-1", MedicineID:"med-1", AssignedUserID:"user-assigned", Dose:"1 compressa", DoseQuantity:1, DoseUnit:domain.UnitTablets, Active:true},
		inventoryQuantity: 10,
		intake: &domain.TherapyIntake{ID:"intake-1", TherapyID:"therapy-1", ScheduledDate:"2026-12-11", ScheduledTime:"08:00", Status:domain.IntakePending},
	}
}

func TestMedicineTherapyAction_OnlyAssignedFamilyMemberCanConfirm(t *testing.T) {
	repo := newMedicineTherapyRepoStub()
	response := medicineActionRequest("other-user", domain.IntakeTaken, repo)
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for another family member, got %d: %s", response.Code, response.Body.String())
	}
	if repo.resolveCalls != 0 {
		t.Fatalf("unauthorized user must not reach repository mutation, calls=%d", repo.resolveCalls)
	}
}

func TestMedicineTherapyAction_AssignedMemberCanConfirmExactlyOnce(t *testing.T) {
	repo := newMedicineTherapyRepoStub()
	response := medicineActionRequest("user-assigned", domain.IntakeTaken, repo)
	if response.Code != http.StatusOK {
		t.Fatalf("expected 200 for assignee, got %d: %s", response.Code, response.Body.String())
	}
	var saved domain.TherapyIntake
	if err := json.Unmarshal(response.Body.Bytes(), &saved); err != nil { t.Fatalf("decode response: %v", err) }
	var savedResult domain.IntakeInventoryResult
	if err := json.Unmarshal(response.Body.Bytes(), &savedResult); err != nil { t.Fatalf("decode response: %v", err) }
	if savedResult.Intake.Status != domain.IntakeTaken || savedResult.Intake.HandledByUserID != "user-assigned" {
		t.Fatalf("unexpected intake response: %+v", savedResult.Intake)
	}
	if savedResult.Medicine == nil || savedResult.Medicine.Quantity != 9 || repo.inventoryQuantity != 9 {
		t.Fatalf("taken dose must decrement stock exactly once, response=%+v stock=%v", savedResult.Medicine, repo.inventoryQuantity)
	}

	response = medicineActionRequest("user-assigned", domain.IntakeNotTaken, repo)
	if response.Code != http.StatusConflict {
		t.Fatalf("expected 409 for second action, got %d: %s", response.Code, response.Body.String())
	}
	if repo.resolveCalls != 2 {
		t.Fatalf("expected one initial update and one guarded retry, got %d", repo.resolveCalls)
	}
}

func TestMedicineTherapyAction_NotTakenDoesNotDeductStock(t *testing.T) {
	repo := newMedicineTherapyRepoStub()
	response := medicineActionRequest("user-assigned", domain.IntakeNotTaken, repo)
	if response.Code != http.StatusOK {
		t.Fatalf("expected 200 for skipped dose, got %d: %s", response.Code, response.Body.String())
	}
	if repo.inventoryQuantity != 10 {
		t.Fatalf("not_taken must not decrement stock, got %v", repo.inventoryQuantity)
	}
}

func TestMedicineTherapyAction_RejectsUnstructuredLegacyDose(t *testing.T) {
	repo := newMedicineTherapyRepoStub()
	repo.therapy.DoseQuantity = 0
	repo.therapy.DoseUnit = ""
	response := medicineActionRequest("user-assigned", domain.IntakeTaken, repo)
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for unstructured legacy dose, got %d: %s", response.Code, response.Body.String())
	}
	if repo.resolveCalls != 0 || repo.inventoryQuantity != 10 {
		t.Fatalf("legacy dose must not mutate intake or inventory: calls=%d stock=%v", repo.resolveCalls, repo.inventoryQuantity)
	}
}

func TestMedicineTherapyAction_RejectsIntakeFromDifferentTherapy(t *testing.T) {
	repo := newMedicineTherapyRepoStub()
	repo.intake.TherapyID = "another-therapy"
	response := medicineActionRequest("user-assigned", domain.IntakeTaken, repo)
	if response.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for mismatched intake, got %d", response.Code)
	}
	if repo.resolveCalls != 0 { t.Fatal("mismatched intake must not be resolved") }
}

var _ domain.TherapyRepository = (*medicineTherapyRepoStub)(nil)
var _ domain.AtomicTherapyInventoryRepository = (*medicineTherapyRepoStub)(nil)
func TestMedicineTherapyReadAccess_IsScopedToAssignee(t *testing.T) {
	repo := newMedicineTherapyRepoStub()
	handler := NewMedicineHandler(nil).WithTherapies(repo, nil)

	listRequest := httptest.NewRequest(http.MethodGet, "/api/v1/medicines/therapies", nil)
	listRequest = listRequest.WithContext(middleware.WithUser(listRequest.Context(), &user.User{
		ID: "other-family-member", Role: user.RoleViewer, Enabled: true,
	}))
	listResponse := httptest.NewRecorder()
	handler.ListTherapies(listResponse, listRequest)
	if listResponse.Code != http.StatusOK {
		t.Fatalf("expected 200 for scoped therapy list, got %d", listResponse.Code)
	}
	if strings.TrimSpace(listResponse.Body.String()) != "[]" {
		t.Fatalf("another family member must not see the assigned person's therapy: %s", listResponse.Body.String())
	}

	getRequest := httptest.NewRequest(http.MethodGet, "/api/v1/medicines/therapies/therapy-1", nil)
	route := chi.NewRouteContext()
	route.URLParams.Add("id", "therapy-1")
	getRequest = getRequest.WithContext(context.WithValue(getRequest.Context(), chi.RouteCtxKey, route))
	getRequest = getRequest.WithContext(middleware.WithUser(getRequest.Context(), &user.User{
		ID: "other-family-member", Role: user.RoleViewer, Enabled: true,
	}))
	getResponse := httptest.NewRecorder()
	handler.GetTherapy(getResponse, getRequest)
	if getResponse.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unassigned member reading therapy detail, got %d", getResponse.Code)
	}
}
