package testkit

import (
	"fmt"
	"sort"
	"strings"
)

// Outcome classifies one counterexample run against the current baseline.
//
// Reproduced means the confirmed failure is still observable in the shipped
// code; Passing means the desired reader-visible behaviour already holds. Both
// flags are independent so a case can be recorded honestly before its fixing
// slice lands, and flipping a fix never rewrites the registry entry.
type Outcome struct {
	Reproduced bool
	Passing    bool
	Detail     string
}

// Counterexample is one registered failure shape from #21–#27.
type Counterexample struct {
	ID       string // stable registry id, e.g. CX-21-01
	Issue    string // source issue, e.g. #21
	Class    string // failure family, e.g. reader-navigation
	Trigger  string // minimal action or fixture state that exposes it
	Expected string // expected reader-visible result once fixed
	Run      func() (Outcome, error)
}

// Result is the executed form of a Counterexample.
type Result struct {
	Case    Counterexample
	Outcome Outcome
	Err     error
}

// Report is a completed registry run.
type Report struct {
	Results []Result
}

// Confirmed returns the number of registered cases.
func (r Report) Confirmed() int { return len(r.Results) }

// Reproduced returns the number of cases whose baseline defect still reproduces.
func (r Report) Reproduced() int {
	count := 0
	for _, result := range r.Results {
		if result.Err == nil && result.Outcome.Reproduced {
			count++
		}
	}
	return count
}

// Passing returns the number of cases whose desired behaviour already holds.
func (r Report) Passing() int {
	count := 0
	for _, result := range r.Results {
		if result.Err == nil && result.Outcome.Passing {
			count++
		}
	}
	return count
}

// Pending returns the number of cases that neither reproduce nor pass, which
// means the case itself must be re-checked (fixture drift or a partial fix).
func (r Report) Pending() int {
	count := 0
	for _, result := range r.Results {
		if result.Err != nil {
			continue
		}
		if !result.Outcome.Reproduced && !result.Outcome.Passing {
			count++
		}
	}
	return count
}

// Errors returns the number of cases that failed to execute at all.
func (r Report) Errors() int {
	count := 0
	for _, result := range r.Results {
		if result.Err != nil {
			count++
		}
	}
	return count
}

// Summary renders the stable counters published with every run.
func (r Report) Summary() string {
	return fmt.Sprintf("confirmed=%d reproduced=%d passing=%d pending=%d errors=%d",
		r.Confirmed(), r.Reproduced(), r.Passing(), r.Pending(), r.Errors())
}

// String renders one line per case plus the summary counter line.
func (r Report) String() string {
	var out strings.Builder
	for _, result := range r.Results {
		state := "pending"
		switch {
		case result.Err != nil:
			state = "error"
		case result.Outcome.Reproduced && result.Outcome.Passing:
			state = "reproduced+passing"
		case result.Outcome.Reproduced:
			state = "reproduced"
		case result.Outcome.Passing:
			state = "passing"
		}
		fmt.Fprintf(&out, "[%s] %s %s class=%s\n", result.Case.Issue, result.Case.ID, state, result.Case.Class)
		fmt.Fprintf(&out, "    trigger:  %s\n", result.Case.Trigger)
		fmt.Fprintf(&out, "    expected: %s\n", result.Case.Expected)
		if result.Err != nil {
			fmt.Fprintf(&out, "    error:    %v\n", result.Err)
		} else if result.Outcome.Detail != "" {
			fmt.Fprintf(&out, "    observed: %s\n", result.Outcome.Detail)
		}
	}
	out.WriteString("counterexamples: " + r.Summary())
	return out.String()
}

// Run executes every case, collecting errors instead of aborting, so one broken
// fixture cannot hide the rest of the registry.
func Run(cases []Counterexample) Report {
	report := Report{Results: make([]Result, 0, len(cases))}
	for _, counterexample := range cases {
		result := Result{Case: counterexample}
		if counterexample.Run == nil {
			result.Err = fmt.Errorf("counterexample %s has no run function", counterexample.ID)
		} else {
			outcome, err := counterexample.Run()
			result.Outcome, result.Err = outcome, err
		}
		report.Results = append(report.Results, result)
	}
	return report
}

// ValidateRegistry reports metadata defects that would make the registry
// unauditable: duplicate ids, missing provenance, or missing expected results.
func ValidateRegistry(cases []Counterexample) []string {
	var problems []string
	seen := map[string]bool{}
	for _, counterexample := range cases {
		switch {
		case strings.TrimSpace(counterexample.ID) == "":
			problems = append(problems, "counterexample with empty id")
		case seen[counterexample.ID]:
			problems = append(problems, "duplicate counterexample id "+counterexample.ID)
		}
		seen[counterexample.ID] = true
		if !strings.HasPrefix(counterexample.Issue, "#") {
			problems = append(problems, counterexample.ID+": issue must be a #-prefixed issue reference")
		}
		if strings.TrimSpace(counterexample.Class) == "" {
			problems = append(problems, counterexample.ID+": missing failure class")
		}
		if strings.TrimSpace(counterexample.Trigger) == "" {
			problems = append(problems, counterexample.ID+": missing trigger")
		}
		if strings.TrimSpace(counterexample.Expected) == "" {
			problems = append(problems, counterexample.ID+": missing expected reader-visible result")
		}
	}
	return problems
}

// SortedClasses lists the failure classes present in the registry, in order.
func SortedClasses(cases []Counterexample) []string {
	set := map[string]bool{}
	for _, counterexample := range cases {
		set[counterexample.Class] = true
	}
	classes := make([]string, 0, len(set))
	for class := range set {
		classes = append(classes, class)
	}
	sort.Strings(classes)
	return classes
}
