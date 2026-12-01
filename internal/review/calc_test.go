package review

// Exact-rational arithmetic is the audit trail of every derived figure, so the
// operators, units, baselines, and rounding modes are tested directly here.

import (
	"errors"
	"testing"
)

func calcRecord(calculations ...Calculation) Record {
	return Record{
		SchemaVersion: SchemaVersion,
		ChapterID:     "calc",
		Evidence:      []Evidence{{ID: "e1", BlockID: "b1", SourceHash: "deadbeef"}},
		Claims: []Claim{
			{ID: "c-a", Kind: KindReported, Evidence: []string{"e1"},
				Meaning: Meaning{Subject: "A", Unit: "%", Value: &Number{Amount: "47", Unit: "%"}}},
			{ID: "c-b", Kind: KindReported, Evidence: []string{"e1"},
				Meaning: Meaning{Subject: "B", Unit: "%", Value: &Number{Amount: "2", Unit: "%"}}},
			{ID: "c-out", Kind: KindComputed, Evidence: []string{"e1"}, Meaning: Meaning{Subject: "Out", Unit: "%"}},
		},
		Calculations: calculations,
	}
}

func computeOneFor(t *testing.T, record Record) Computed {
	t.Helper()
	computed, err := ComputeAll(record)
	if err != nil {
		t.Fatalf("ComputeAll: %v", err)
	}
	for _, item := range computed {
		if item.ID == "k" {
			return item
		}
	}
	t.Fatalf("calculation k missing: %#v", computed)
	return Computed{}
}

func TestWhitelistedOperatorsAreExact(t *testing.T) {
	cases := []struct {
		name      string
		op        string
		inputs    []CalcInput
		unit      string
		precision int
		want      string
	}{
		{"add", OpAdd, []CalcInput{{Ref: "claim:c-a"}, {Amount: "3", Unit: "%"}}, "%", 0, "50%"},
		{"sub", OpSub, []CalcInput{{Ref: "claim:c-a"}, {Amount: "7", Unit: "%"}}, "%", 0, "40%"},
		{"mul", OpMul, []CalcInput{{Amount: "3", Unit: ""}, {Amount: "4", Unit: ""}}, "count", 0, "12 count"},
		{"div", OpDiv, []CalcInput{{Amount: "1", Unit: ""}, {Amount: "3", Unit: ""}}, "count", 4, "0.3333 count"},
		{"pct_point_add", OpPctPointAdd, []CalcInput{{Ref: "claim:c-a"}, {Ref: "claim:c-b", Unit: "%"}}, "%", 0, "49%"},
		{"pct_point_sub", OpPctPointSub, []CalcInput{{Ref: "claim:c-a"}, {Ref: "claim:c-b", Unit: "%"}}, "%", 0, "45%"},
		{"relative_remaining_reduction", OpRelativeRemainingReduction,
			[]CalcInput{{Ref: "claim:c-a"}, {Ref: "claim:c-b", Role: "reduction"}}, "%", 2, "48.06%"},
		{"ratio", OpRatio, []CalcInput{{Amount: "3", Unit: ""}, {Amount: "4", Unit: ""}}, "count", 2, "0.75 count"},
		{"pct_change", OpPctChange, []CalcInput{{Amount: "120", Unit: "cases"}, {Amount: "100", Unit: "cases", Role: "baseline"}},
			"%", 1, "20.0%"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			record := calcRecord(Calculation{
				ID: "k", ClaimID: "c-out", Op: tc.op, Inputs: tc.inputs, Unit: tc.unit,
				Assumption: Assumption{ID: "a", Text: "synthetic assumption", Unit: tc.unit},
				Precision:  tc.precision,
			})
			computed := computeOneFor(t, record)
			if computed.Display != tc.want {
				t.Fatalf("%s display = %q, want %q (exact %s)", tc.op, computed.Display, tc.want, computed.Exact)
			}
			if computed.Formula == "" {
				t.Fatalf("%s produced no formula", tc.op)
			}
			// The formula is reader-facing: every percentage operand keeps its
			// unit, so the reader never has to infer which numbers are shares.
			if tc.op == OpRelativeRemainingReduction && computed.Formula != "47% + (100% − 47%) × 2% = 48.06%" {
				t.Fatalf("relative reduction formula = %q", computed.Formula)
			}
		})
	}
}

func TestPercentagePointsAndRelativeReductionStayDistinct(t *testing.T) {
	record := calcRecord(
		Calculation{ID: "k", ClaimID: "c-out", Op: OpPctPointAdd,
			Inputs:     []CalcInput{{Ref: "claim:c-a"}, {Ref: "claim:c-b", Unit: "%"}},
			Unit:       "%",
			Assumption: Assumption{ID: "pp", Text: "percentage points", Unit: "%"},
			Precision:  0},
		Calculation{ID: "k2", ClaimID: "c-out", Op: OpRelativeRemainingReduction,
			Inputs:     []CalcInput{{Ref: "claim:c-a"}, {Ref: "claim:c-b", Role: "reduction"}},
			Unit:       "%",
			Assumption: Assumption{ID: "rel", Text: "relative reduction of remaining risk", Unit: "%"},
			Precision:  2},
	)
	computed, err := ComputeAll(record)
	if err != nil {
		t.Fatalf("ComputeAll: %v", err)
	}
	byID := map[string]Computed{}
	for _, item := range computed {
		byID[item.ID] = item
	}
	if byID["k"].Display != "49%" || byID["k2"].Display != "48.06%" {
		t.Fatalf("pp=%q relative=%q, want 49%% and 48.06%%", byID["k"].Display, byID["k2"].Display)
	}
	if byID["k"].Exact == byID["k2"].Exact {
		t.Fatalf("the two readings collapse to the same exact value")
	}
}

func TestRoundingModes(t *testing.T) {
	cases := []struct {
		mode      string
		precision int
		want      string
	}{
		{RoundHalfUp, 2, "2.35 count"},
		{RoundHalfEven, 2, "2.34 count"},
		{RoundFloor, 2, "2.34 count"},
		{RoundCeil, 2, "2.35 count"},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			record := calcRecord(Calculation{
				ID: "k", ClaimID: "c-out", Op: OpDiv,
				Inputs:     []CalcInput{{Amount: "2.345", Unit: "count"}, {Amount: "1", Unit: "count"}},
				Unit:       "count",
				Assumption: Assumption{ID: "a", Text: "synthetic", Unit: "count"},
				Precision:  tc.precision, Rounding: tc.mode,
			})
			computed := computeOneFor(t, record)
			if computed.Display != tc.want {
				t.Fatalf("%s = %q, want %q", tc.mode, computed.Display, tc.want)
			}
		})
	}
}

func TestCalculationRejectionsAreStructured(t *testing.T) {
	cases := []struct {
		name string
		calc Calculation
		code string
	}{
		{
			name: "missing baseline",
			calc: Calculation{ID: "k", ClaimID: "c-out", Op: OpPctChange,
				Inputs:     []CalcInput{{Amount: "120", Unit: "cases"}, {Amount: "100", Unit: "cases"}},
				Unit:       "%",
				Assumption: Assumption{ID: "a", Text: "synthetic", Unit: "%"}, Precision: 1},
			code: "CALC_MISSING_BASELINE",
		},
		{
			name: "incompatible units",
			calc: Calculation{ID: "k", ClaimID: "c-out", Op: OpAdd,
				Inputs:     []CalcInput{{Amount: "1", Unit: "USD"}, {Amount: "2", Unit: "EUR"}},
				Unit:       "USD",
				Assumption: Assumption{ID: "a", Text: "synthetic", Unit: "USD"}, Precision: 0},
			code: "CALC_UNIT_MISMATCH",
		},
		{
			name: "divide by zero",
			calc: Calculation{ID: "k", ClaimID: "c-out", Op: OpDiv,
				Inputs:     []CalcInput{{Amount: "1", Unit: "count"}, {Amount: "0", Unit: "count"}},
				Unit:       "count",
				Assumption: Assumption{ID: "a", Text: "synthetic", Unit: "count"}, Precision: 2},
			code: "CALC_DIVIDE_BY_ZERO",
		},
		{
			name: "typed display disagreeing with the recomputation",
			calc: Calculation{ID: "k", ClaimID: "c-out", Op: OpPctPointAdd,
				Inputs:          []CalcInput{{Ref: "claim:c-a"}, {Ref: "claim:c-b", Unit: "%"}},
				Unit:            "%",
				Assumption:      Assumption{ID: "a", Text: "synthetic", Unit: "%"},
				Precision:       0,
				ExpectedDisplay: "50%"},
			code: "CALC_OUTPUT_MISMATCH",
		},
		{
			name: "unlisted operator",
			calc: Calculation{ID: "k", ClaimID: "c-out", Op: "smooth",
				Inputs:     []CalcInput{{Amount: "1", Unit: "%"}},
				Unit:       "%",
				Assumption: Assumption{ID: "a", Text: "synthetic", Unit: "%"}},
			code: "CALC_UNKNOWN_OP",
		},
		{
			name: "missing assumption",
			calc: Calculation{ID: "k", ClaimID: "c-out", Op: OpAdd,
				Inputs: []CalcInput{{Amount: "1", Unit: "%"}, {Amount: "2", Unit: "%"}},
				Unit:   "%"},
			code: "CALC_ASSUMPTION_REQUIRED",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ComputeAll(calcRecord(tc.calc))
			var single *Error
			if !errors.As(err, &single) || single.Code != tc.code {
				t.Fatalf("code = %v, want %s", err, tc.code)
			}
		})
	}
}

func TestCalculationCycleIsRejected(t *testing.T) {
	record := calcRecord(
		Calculation{ID: "k", ClaimID: "c-out", Op: OpAdd,
			Inputs:     []CalcInput{{Amount: "1", Unit: "%"}, {Ref: "calc:k2", Unit: "%"}},
			Unit:       "%",
			Assumption: Assumption{ID: "a", Text: "synthetic", Unit: "%"}},
		Calculation{ID: "k2", ClaimID: "c-out", Op: OpAdd,
			Inputs:     []CalcInput{{Amount: "1", Unit: "%"}, {Ref: "calc:k", Unit: "%"}},
			Unit:       "%",
			Assumption: Assumption{ID: "b", Text: "synthetic", Unit: "%"}},
	)
	_, err := ComputeAll(record)
	var single *Error
	if !errors.As(err, &single) || single.Code != "CALC_CYCLE" {
		t.Fatalf("cycle code = %v", err)
	}
}
