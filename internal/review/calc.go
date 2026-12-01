package review

import (
	"fmt"
	"math/big"
	"strings"
)

// Calculation operators. The whitelist is deliberately small, audited, and
// closes over exact rational arithmetic; anything outside it is rejected
// (CALC_UNKNOWN_OP) so a delivery can never smuggle in an ad-hoc formula.
const (
	OpAdd                        = "add"
	OpSub                        = "sub"
	OpMul                        = "mul"
	OpDiv                        = "div"
	OpPctPointAdd                = "pct_point_add"
	OpPctPointSub                = "pct_point_sub"
	OpRelativeRemainingReduction = "relative_remaining_reduction"
	OpRatio                      = "ratio"
	OpPctChange                  = "pct_change"
)

// Rounding modes.
const (
	RoundHalfUp   = "half_up"
	RoundHalfEven = "half_even"
	RoundFloor    = "floor"
	RoundCeil     = "ceil"
)

// AllowedCalculationOps is the audited operator whitelist, in a stable order.
var AllowedCalculationOps = []string{
	OpAdd, OpSub, OpMul, OpDiv, OpPctPointAdd, OpPctPointSub,
	OpRelativeRemainingReduction, OpRatio, OpPctChange,
}

// AllowedRoundingModes lists every accepted rounding mode.
var AllowedRoundingModes = []string{RoundHalfUp, RoundHalfEven, RoundFloor, RoundCeil}

var allowedOpSet = func() map[string]bool {
	out := make(map[string]bool, len(AllowedCalculationOps))
	for _, op := range AllowedCalculationOps {
		out[op] = true
	}
	return out
}()

// ComputedInput is one resolved operand with the value the reader is shown.
type ComputedInput struct {
	Ref   string `json:"ref,omitempty"`
	Label string `json:"label,omitempty"`
	Value string `json:"value"`
	Unit  string `json:"unit,omitempty"`
	Role  string `json:"role,omitempty"`
}

// Computed is the deterministic result of one whitelisted calculation.
type Computed struct {
	ID           string          `json:"id"`
	ClaimID      string          `json:"claimId"`
	Op           string          `json:"op"`
	Exact        string          `json:"exact"`
	Value        string          `json:"value"`
	Display      string          `json:"display"`
	Formula      string          `json:"formula"`
	Inputs       []ComputedInput `json:"inputs"`
	Unit         string          `json:"unit,omitempty"`
	Assumption   string          `json:"assumption,omitempty"`
	AssumptionID string          `json:"assumptionId,omitempty"`
	Precision    int             `json:"precision"`
	Rounding     string          `json:"rounding,omitempty"`
}

// ComputeAll recomputes every calculation in dependency order. A cycle, an
// unknown reference, an incompatible unit, a missing baseline, or a division by
// zero rejects the batch with a structured *Error.
func ComputeAll(record Record) ([]Computed, error) {
	byID := make(map[string]Calculation, len(record.Calculations))
	for _, calculation := range record.Calculations {
		if _, duplicate := byID[calculation.ID]; duplicate {
			return nil, newError("CALC_DUPLICATE_ID", "calculations/"+calculation.ID,
				fmt.Sprintf("calculation id %q is defined more than once", calculation.ID),
				"Give each calculation a unique id.")
		}
		byID[calculation.ID] = calculation
	}
	// One assumption id may never be reused with an incompatible unit: swapping
	// the unit while keeping the old assumption is exactly the "reuse" failure.
	assumptionUnits := map[string]string{}
	for _, calculation := range record.Calculations {
		id := strings.TrimSpace(calculation.Assumption.ID)
		if id == "" {
			continue
		}
		unit := strings.TrimSpace(calculation.Assumption.Unit)
		if previous, seen := assumptionUnits[id]; seen {
			if !sameUnit(previous, unit) {
				return nil, newError("CALC_ASSUMPTION_UNIT_CONFLICT", "calculations/"+calculation.ID+"/assumption/unit",
					fmt.Sprintf("assumption %q declares unit %q but is reused with unit %q", id, previous, unit),
					"Give the incompatible assumption its own id and unit, or keep the original unit.")
			}
			continue
		}
		assumptionUnits[id] = unit
		if unit != "" && !unitCompatible(calculation.Unit, unit) {
			return nil, newError("CALC_ASSUMPTION_UNIT_CONFLICT", "calculations/"+calculation.ID+"/unit",
				fmt.Sprintf("calculation unit %q is incompatible with assumption %q in unit %q", calculation.Unit, id, unit),
				"State the assumption in the unit the calculation actually produces.")
		}
	}

	state := map[string]int{} // 1 visiting, 2 done
	computed := map[string]Computed{}
	var order []string
	var visit func(id string) error
	visit = func(id string) error {
		switch state[id] {
		case 1:
			return newError("CALC_CYCLE", "calculations/"+id,
				fmt.Sprintf("calculation %q depends on itself through its inputs", id),
				"Break the cycle: a derived value may only reference calculations defined before it.")
		case 2:
			return nil
		}
		calculation, ok := byID[id]
		if !ok {
			return newError("CALC_INPUT_UNKNOWN", "calculations/"+id,
				fmt.Sprintf("calculation %q does not exist", id),
				"Reference an existing calculation id, claim id, or evidence id.")
		}
		state[id] = 1
		for _, input := range calculation.Inputs {
			if dependency := calcRefID(input.Ref); dependency != "" {
				if err := visit(dependency); err != nil {
					return err
				}
			}
		}
		result, err := computeOne(record, calculation, computed)
		if err != nil {
			return err
		}
		state[id] = 2
		computed[id] = result
		order = append(order, id)
		return nil
	}
	ids := make([]string, 0, len(record.Calculations))
	for _, calculation := range record.Calculations {
		ids = append(ids, calculation.ID)
	}
	for _, id := range ids {
		if err := visit(id); err != nil {
			return nil, err
		}
	}
	out := make([]Computed, 0, len(order))
	for _, id := range order {
		out = append(out, computed[id])
	}
	return out, nil
}

func calcRefID(ref string) string {
	ref = strings.TrimSpace(ref)
	if !strings.HasPrefix(strings.ToLower(ref), "calc:") {
		return ""
	}
	return strings.TrimSpace(ref[len("calc:"):])
}

func computeOne(record Record, calculation Calculation, computed map[string]Computed) (Computed, error) {
	path := "calculations/" + calculation.ID
	if !allowedOpSet[calculation.Op] {
		return Computed{}, newError("CALC_UNKNOWN_OP", path+"/op",
			fmt.Sprintf("operator %q is not in the audited whitelist", calculation.Op),
			"Use one of: "+strings.Join(AllowedCalculationOps, ", ")+".")
	}
	if strings.TrimSpace(calculation.Assumption.Text) == "" && strings.TrimSpace(calculation.Assumption.ID) == "" {
		return Computed{}, newError("CALC_ASSUMPTION_REQUIRED", path+"/assumption",
			"a derived value must declare the assumption it depends on",
			"Set assumption.text or an assumption.id resolved from the expression table.")
	}
	if calculation.Precision < 0 || calculation.Precision > 12 {
		return Computed{}, newError("CALC_PRECISION_INVALID", path+"/precision",
			fmt.Sprintf("precision %d is outside 0..12", calculation.Precision),
			"Declare the exact number of decimal places the reader should see.")
	}
	mode := strings.TrimSpace(calculation.Rounding)
	if mode == "" {
		mode = RoundHalfUp
	}
	if !containsString(AllowedRoundingModes, mode) {
		return Computed{}, newError("CALC_ROUNDING_INVALID", path+"/rounding",
			fmt.Sprintf("rounding mode %q is not supported", mode),
			"Use half_up, half_even, floor, or ceil.")
	}
	if len(calculation.Inputs) == 0 {
		return Computed{}, newError("CALC_INPUT_UNKNOWN", path+"/inputs",
			"a calculation needs at least one input",
			"Bind each operand to a claim, evidence block, or calculation id.")
	}
	if len(calculation.Inputs) < 2 && binaryOp(calculation.Op) {
		return Computed{}, newError("CALC_INPUT_ARITY", path+"/inputs",
			fmt.Sprintf("operator %q needs exactly two inputs, got %d", calculation.Op, len(calculation.Inputs)),
			"Provide the value and the operand it is combined with.")
	}

	inputs := make([]ComputedInput, 0, len(calculation.Inputs))
	values := make([]*big.Rat, 0, len(calculation.Inputs))
	displays := make([]string, 0, len(calculation.Inputs))
	for index, input := range calculation.Inputs {
		value, resolved, err := resolveInput(record, calculation, input, computed)
		if err != nil {
			return Computed{}, err
		}
		values = append(values, value)
		displays = append(displays, resolved.Value)
		inputs = append(inputs, ComputedInput{
			Ref: input.Ref, Label: resolved.Label, Value: resolved.Value,
			Unit: resolved.Unit, Role: input.Role,
		})
		_ = index
	}

	if err := checkUnits(calculation, inputs); err != nil {
		return Computed{}, err
	}

	var (
		result  *big.Rat
		formula string
		outUnit string
	)
	switch calculation.Op {
	case OpAdd:
		result = new(big.Rat)
		for _, value := range values {
			result.Add(result, value)
		}
		formula = strings.Join(displays, " + ") + " = " + formatRat(result, calculation.Precision, mode) + percentSuffix(calculation, inputs)
	case OpSub:
		result = new(big.Rat).Sub(values[0], values[1])
		formula = displays[0] + " − " + displays[1] + " = " + formatRat(result, calculation.Precision, mode) + percentSuffix(calculation, inputs)
	case OpMul:
		result = new(big.Rat).SetInt64(1)
		for _, value := range values {
			result.Mul(result, value)
		}
		formula = strings.Join(displays, " × ") + " = " + formatRat(result, calculation.Precision, mode)
	case OpDiv:
		if values[1].Sign() == 0 {
			return Computed{}, newError("CALC_DIVIDE_BY_ZERO", path+"/inputs",
				"the divisor is zero, so the derived value is undefined",
				"Bind a non-zero denominator or drop the derived claim.")
		}
		result = new(big.Rat).Quo(values[0], values[1])
		formula = displays[0] + " ÷ " + displays[1] + " = " + formatRat(result, calculation.Precision, mode)
	case OpPctPointAdd:
		result = new(big.Rat).Add(values[0], values[1])
		formula = displays[0] + " + " + strings.TrimSuffix(displays[1], "%") + " pp = " + formatRat(result, calculation.Precision, mode) + "%"
		outUnit = "%"
	case OpPctPointSub:
		result = new(big.Rat).Sub(values[0], values[1])
		formula = displays[0] + " − " + strings.TrimSuffix(displays[1], "%") + " pp = " + formatRat(result, calculation.Precision, mode) + "%"
		outUnit = "%"
	case OpRelativeRemainingReduction:
		if err := requireBaseline(calculation, path); err != nil {
			return Computed{}, err
		}
		// 1 − (1 − p) × (1 − r) expressed on a 100-point scale, i.e.
		// p + (100 − p) × r / 100. The display keeps "%" on every operand so the
		// reader never has to guess which numbers are percentages.
		hundred := new(big.Rat).SetInt64(100)
		remaining := new(big.Rat).Sub(hundred, values[0])
		delta := new(big.Rat).Mul(remaining, values[1])
		delta.Quo(delta, hundred)
		result = new(big.Rat).Add(values[0], delta)
		start, step := displays[0], displays[1]
		if !strings.HasSuffix(start, "%") {
			start += "%"
		}
		formula = fmt.Sprintf("%s + (100%% − %s) × %s = %s%%",
			start, start,
			step, formatRat(result, calculation.Precision, mode))
		outUnit = "%"
	case OpRatio:
		if values[1].Sign() == 0 {
			return Computed{}, newError("CALC_DIVIDE_BY_ZERO", path+"/inputs",
				"the ratio denominator is zero",
				"Bind a non-zero reference value.")
		}
		result = new(big.Rat).Quo(values[0], values[1])
		formula = displays[0] + " ÷ " + displays[1] + " = " + formatRat(result, calculation.Precision, mode)
	case OpPctChange:
		if err := requireBaseline(calculation, path); err != nil {
			return Computed{}, err
		}
		if values[1].Sign() == 0 {
			return Computed{}, newError("CALC_DIVIDE_BY_ZERO", path+"/inputs",
				"the baseline is zero, so a percentage change is undefined",
				"Bind a non-zero baseline.")
		}
		diff := new(big.Rat).Sub(values[0], values[1])
		diff.Mul(diff, new(big.Rat).SetInt64(100))
		result = diff.Quo(diff, values[1])
		formula = fmt.Sprintf("(%s − %s) ÷ %s × 100 = %s%%",
			strings.TrimSuffix(displays[0], "%"),
			strings.TrimSuffix(displays[1], "%"),
			strings.TrimSuffix(displays[1], "%"),
			formatRat(result, calculation.Precision, mode))
		outUnit = "%"
	}

	unit := strings.TrimSpace(calculation.Unit)
	if unit == "" {
		unit = outUnit
		if unit == "" && len(inputs) > 0 {
			unit = inputs[0].Unit
		}
	}
	if outUnit != "" && !sameUnit(unitClass(unit), unitClass(outUnit)) {
		return Computed{}, newError("CALC_UNIT_MISMATCH", path+"/unit",
			fmt.Sprintf("operator %q produces %q but the calculation declares %q", calculation.Op, outUnit, unit),
			"Declare the unit the operator actually produces.")
	}
	display := formatRat(result, calculation.Precision, mode)
	if unit != "" && unitClass(unit) == "percent" {
		display += "%"
	} else if unit != "" {
		display += " " + unit
	}
	if expected := strings.TrimSpace(calculation.ExpectedDisplay); expected != "" && expected != display {
		return Computed{}, newError("CALC_OUTPUT_MISMATCH", path+"/expectedDisplay",
			fmt.Sprintf("declared display %q does not match the recomputed value %q", expected, display),
			"Let the compiler write the display from the recomputed value instead of typing it by hand.")
	}
	return Computed{
		ID:           calculation.ID,
		ClaimID:      calculation.ClaimID,
		Op:           calculation.Op,
		Exact:        result.RatString(),
		Value:        display,
		Display:      display,
		Formula:      formula,
		Inputs:       inputs,
		Unit:         unit,
		Assumption:   calculation.Assumption.Text,
		AssumptionID: calculation.Assumption.ID,
		Precision:    calculation.Precision,
		Rounding:     mode,
	}, nil
}

func resolveInput(record Record, calculation Calculation, input CalcInput, computed map[string]Computed) (*big.Rat, ComputedInput, error) {
	path := "calculations/" + calculation.ID + "/inputs"
	unit := input.Unit
	amount := strings.TrimSpace(input.Amount)
	label := input.Label
	ref := strings.TrimSpace(input.Ref)

	switch {
	case strings.HasPrefix(strings.ToLower(ref), "calc:"):
		id := calcRefID(ref)
		result, ok := computed[id]
		if !ok {
			return nil, ComputedInput{}, newError("CALC_INPUT_UNKNOWN", path,
				fmt.Sprintf("calculation %q is not available", id),
				"Reference a calculation defined earlier in the record.")
		}
		amount = strings.TrimSuffix(strings.TrimSpace(result.Value), "%")
		if unit == "" {
			unit = result.Unit
		}
		if label == "" {
			label = result.ID
		}
	case strings.HasPrefix(strings.ToLower(ref), "claim:"):
		id := strings.TrimSpace(ref[len("claim:"):])
		claim, ok := record.ClaimByID(id)
		if !ok {
			return nil, ComputedInput{}, newError("CALC_INPUT_UNKNOWN", path,
				fmt.Sprintf("claim %q does not exist", id),
				"Bind the operand to a claim in this record.")
		}
		if amount == "" {
			if claim.Meaning.Value == nil || strings.TrimSpace(claim.Meaning.Value.Amount) == "" {
				return nil, ComputedInput{}, newError("CALC_INPUT_MISSING_VALUE", path,
					fmt.Sprintf("claim %q has no structured numeric value", id),
					"Add meaning.value.amount, or pass the operand amount explicitly.")
			}
			amount = claim.Meaning.Value.Amount
		}
		if unit == "" && claim.Meaning.Value != nil {
			unit = claim.Meaning.Value.Unit
		}
		if unit == "" {
			unit = claim.Meaning.Unit
		}
		if label == "" {
			label = firstNonEmpty(claim.Meaning.Subject, claim.ID)
		}
	case strings.HasPrefix(strings.ToLower(ref), "evidence:"):
		id := strings.TrimSpace(ref[len("evidence:"):])
		if _, ok := record.EvidenceByID(id); !ok {
			return nil, ComputedInput{}, newError("CALC_INPUT_UNKNOWN", path,
				fmt.Sprintf("evidence %q does not exist", id),
				"Bind the operand to evidence in this record.")
		}
		if amount == "" {
			return nil, ComputedInput{}, newError("CALC_INPUT_MISSING_VALUE", path,
				fmt.Sprintf("evidence %q carries no numeric amount", id),
				"Pass the reported amount explicitly for an evidence operand.")
		}
		if label == "" {
			label = id
		}
	case ref != "":
		return nil, ComputedInput{}, newError("CALC_INPUT_UNKNOWN", path,
			fmt.Sprintf("input reference %q is not supported", ref),
			"Use claim:<id>, evidence:<id>, calc:<id>, or a literal amount.")
	}

	if amount == "" {
		return nil, ComputedInput{}, newError("CALC_INPUT_MISSING_VALUE", path,
			"an input has neither an amount nor a resolvable reference",
			"Pass amount and unit for every literal operand.")
	}
	value, err := parseAmount(amount)
	if err != nil {
		return nil, ComputedInput{}, newError("CALC_INPUT_INVALID", path,
			fmt.Sprintf("amount %q is not an exact decimal or rational literal", amount),
			"Use an exact literal such as 47, 0.47, or 47/100; never a rounded float.")
	}
	display := formatAmount(value, unit)
	return value, ComputedInput{Ref: input.Ref, Label: label, Value: display, Unit: unit, Role: input.Role}, nil
}

func checkUnits(calculation Calculation, inputs []ComputedInput) error {
	path := "calculations/" + calculation.ID + "/inputs"
	first := unitClass(inputs[0].Unit)
	for _, input := range inputs[1:] {
		if !sameUnit(first, unitClass(input.Unit)) {
			return newError("CALC_UNIT_MISMATCH", path,
				fmt.Sprintf("inputs mix incompatible units %q and %q", inputs[0].Unit, input.Unit),
				"Convert every operand to one unit, or compute the values separately.")
		}
	}
	switch calculation.Op {
	case OpPctPointAdd, OpPctPointSub, OpRelativeRemainingReduction:
		for _, input := range inputs {
			if class := unitClass(input.Unit); class != "percent" {
				return newError("CALC_UNIT_MISMATCH", path,
					fmt.Sprintf("operator %q needs percentages, got unit %q", calculation.Op, input.Unit),
					"Express every operand of a percentage-point or relative-reduction calculation as a percentage.")
			}
		}
	}
	return nil
}

func requireBaseline(calculation Calculation, path string) error {
	if len(calculation.Inputs) < 2 {
		return newError("CALC_MISSING_BASELINE", path+"/inputs",
			fmt.Sprintf("operator %q needs a baseline input", calculation.Op),
			"Bind the value and the baseline it is measured against, and mark the baseline role.")
	}
	baseline := calculation.Inputs[1]
	role := strings.ToLower(strings.TrimSpace(baseline.Role))
	if role == "baseline" || role == "reduction" || baseline.Baseline != nil {
		return nil
	}
	return newError("CALC_MISSING_BASELINE", path+"/inputs",
		fmt.Sprintf("operator %q has no declared baseline", calculation.Op),
		"Mark the second operand with role \"baseline\" (or \"reduction\") so the reader knows what the value is measured against.")
}

func binaryOp(op string) bool {
	switch op {
	case OpSub, OpDiv, OpPctPointAdd, OpPctPointSub, OpRelativeRemainingReduction, OpRatio, OpPctChange:
		return true
	default:
		return false
	}
}

// parseAmount parses an exact decimal or rational literal. A trailing percent
// sign is accepted and stripped; the value stays on the 0..100 percentage scale.
func parseAmount(raw string) (*big.Rat, error) {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimSuffix(trimmed, "%")
	trimmed = strings.ReplaceAll(trimmed, "_", "")
	trimmed = strings.ReplaceAll(trimmed, ",", "")
	if trimmed == "" {
		return nil, fmt.Errorf("empty amount")
	}
	value, ok := new(big.Rat).SetString(trimmed)
	if !ok {
		return nil, fmt.Errorf("invalid amount %q", raw)
	}
	return value, nil
}

func formatAmount(value *big.Rat, unit string) string {
	text := formatRat(value, 6, RoundHalfUp)
	if unitClass(unit) == "percent" {
		return strings.TrimSuffix(text, ".000000") + "%"
	}
	if unit != "" {
		return text + " " + unit
	}
	return text
}

func formatRat(value *big.Rat, precision int, mode string) string {
	scaled := scaledInt(value, precision, mode)
	negative := scaled.Sign() < 0
	digits := new(big.Int).Abs(scaled).String()
	if precision == 0 {
		if negative {
			return "-" + digits
		}
		return digits
	}
	for len(digits) <= precision {
		digits = "0" + digits
	}
	cut := len(digits) - precision
	out := digits[:cut] + "." + digits[cut:]
	if negative {
		out = "-" + out
	}
	return out
}

func scaledInt(value *big.Rat, precision int, mode string) *big.Int {
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(precision)), nil)
	numerator := new(big.Int).Mul(value.Num(), scale)
	denominator := value.Denom()
	quotient, remainder := new(big.Int).QuoRem(numerator, denominator, new(big.Int))
	if remainder.Sign() == 0 {
		return quotient
	}
	negative := value.Sign() < 0
	switch mode {
	case RoundFloor:
		if negative {
			quotient.Sub(quotient, big.NewInt(1))
		}
	case RoundCeil:
		if !negative {
			quotient.Add(quotient, big.NewInt(1))
		}
	default:
		twice := new(big.Int).Abs(remainder)
		twice.Lsh(twice, 1)
		compare := twice.Cmp(denominator)
		roundAway := compare > 0
		if compare == 0 {
			if mode == RoundHalfEven {
				roundAway = quotient.Bit(0) == 1
			} else {
				roundAway = true
			}
		}
		if roundAway {
			if negative {
				quotient.Sub(quotient, big.NewInt(1))
			} else {
				quotient.Add(quotient, big.NewInt(1))
			}
		}
	}
	return quotient
}

// unitClass normalizes a unit into a comparability class. Percentage points and
// percentages share the percent class so `47% + 2 pp` is expressible, while a
// currency or count unit can never be silently mixed with a percentage.
func unitClass(unit string) string {
	normalized := strings.ToLower(strings.TrimSpace(unit))
	switch normalized {
	case "", "1", "number", "count", "ratio", "x":
		return "count"
	case "%", "pct", "percent", "percentage", "percentage_point", "percentage points", "percentage-points", "pp", "百分点":
		return "percent"
	}
	if strings.HasPrefix(normalized, "%") {
		return "percent"
	}
	return "other:" + normalized
}

func sameUnit(a, b string) bool {
	return unitClass(a) == unitClass(b)
}

func unitCompatible(calculationUnit, assumptionUnit string) bool {
	return unitClass(calculationUnit) == unitClass(assumptionUnit)
}

func percentSuffix(calculation Calculation, inputs []ComputedInput) string {
	unit := strings.TrimSpace(calculation.Unit)
	if unit == "" && len(inputs) > 0 {
		unit = inputs[0].Unit
	}
	if unitClass(unit) == "percent" {
		return "%"
	}
	return ""
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
