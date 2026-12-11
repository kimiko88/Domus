package medicine_test

import (
	"errors"
	"testing"

	"github.com/domus-hub/domus/internal/domain/medicine"
)

func validTherapy() *medicine.Therapy {
	return &medicine.Therapy{
		MedicineID: "med-1",
		AssignedUserID: "user-1",
		Dose: "1 compressa",
		Times: []string{"20:00", "08:00"},
		StartDate: "2026-12-11",
		EndDate: "2026-12-18",
		NotifyFamily: true,
		Active: true,
	}
}

func TestTherapy_ValidateNormalizesTimes(t *testing.T) {
	therapy := validTherapy()
	if err := therapy.Validate(); err != nil {
		t.Fatalf("valid therapy rejected: %v", err)
	}
	if therapy.Times[0] != "08:00" || therapy.Times[1] != "20:00" {
		t.Fatalf("times should be sorted, got %v", therapy.Times)
	}
}

func TestTherapy_ValidateRejectsUnsafeOrAmbiguousSchedules(t *testing.T) {
	tests := []struct {
		name string
		mutate func(*medicine.Therapy)
	}{
		{name: "missing medicine", mutate: func(v *medicine.Therapy) { v.MedicineID = "" }},
		{name: "missing assignee", mutate: func(v *medicine.Therapy) { v.AssignedUserID = "" }},
		{name: "missing dose", mutate: func(v *medicine.Therapy) { v.Dose = "  " }},
		{name: "invalid date", mutate: func(v *medicine.Therapy) { v.StartDate = "11/12/2026" }},
		{name: "end before start", mutate: func(v *medicine.Therapy) { v.EndDate = "2026-12-10" }},
		{name: "invalid time", mutate: func(v *medicine.Therapy) { v.Times = []string{"25:70"} }},
		{name: "duplicate time", mutate: func(v *medicine.Therapy) { v.Times = []string{"08:00", "08:00"} }},
		{name: "too many times", mutate: func(v *medicine.Therapy) { v.Times = []string{"00:00","03:00","06:00","09:00","12:00","15:00","18:00","21:00","23:00"} }},
		{name: "empty time list", mutate: func(v *medicine.Therapy) { v.Times = nil }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			therapy := validTherapy()
			test.mutate(therapy)
			if err := therapy.Validate(); !errors.Is(err, medicine.ErrInvalidTherapy) {
				t.Fatalf("expected ErrInvalidTherapy, got %v", err)
			}
		})
	}
}
