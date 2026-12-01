package export

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"deepread/internal/openuilang"
)

const (
	MaxIslandStates = 64
	MaxIslandBytes  = 128 * 1024
)

type islandDimension struct {
	target string
	values []any
	keys   []string
}

type islandState struct {
	key         string
	values      []any
	html        string
	transitions map[string]string
}

type islandResult struct {
	html     string
	warnings []string
	reactive bool
}

type islandEvaluator func(map[string]any) (*openuilang.Element, *openuilang.Session, error)

func bindingForControl(el *openuilang.Element) (*openuilang.Binding, bool) {
	if el == nil {
		return nil, false
	}
	name := ""
	switch el.Type {
	case "SegmentedControl", "RadioGroup", "Select", "Slider":
		name = "value"
	case "Checkbox":
		name = "checked"
	default:
		return nil, false
	}
	binding, ok := property(el.Props, name).(*openuilang.Binding)
	return binding, ok && binding != nil && binding.Target != ""
}

func reactiveAction(el *openuilang.Element) (*openuilang.ActionPlan, bool) {
	if el == nil || el.Type != "Button" && el.Type != "IconButton" && el.Type != "Pressable" {
		return nil, false
	}
	plan, ok := property(el.Props, "action").(*openuilang.ActionPlan)
	if !ok || plan == nil {
		return nil, false
	}
	reactive := false
	for _, step := range plan.Steps {
		if step.Type == "set" || step.Type == "reset" {
			reactive = true
		}
	}
	return plan, reactive
}

func isIslandControlElement(el *openuilang.Element) bool {
	if el == nil {
		return false
	}
	if _, ok := bindingForControl(el); ok {
		return true
	}
	_, ok := reactiveAction(el)
	return ok
}

func walkIslandElements(value any, visit func(*openuilang.Element)) {
	switch value := value.(type) {
	case []any:
		for _, item := range value {
			walkIslandElements(item, visit)
		}
	case *openuilang.Object:
		if value != nil {
			for _, key := range value.Keys {
				walkIslandElements(value.Values[key], visit)
			}
		}
	case *openuilang.Element:
		if value == nil {
			return
		}
		visit(value)
		if value.Props != nil {
			for _, key := range value.Props.Keys {
				walkIslandElements(value.Props.Values[key], visit)
			}
		}
	}
}

func islandValueKey(value any) string {
	switch value := value.(type) {
	case nil:
		return "null:"
	case string:
		return "string:" + value
	case float64:
		return "number:" + formatFloat(value)
	case bool:
		return "bool:" + strconv.FormatBool(value)
	default:
		return fmt.Sprintf("%T:%v", value, value)
	}
}

func unwrapIslandValue(value any) any {
	if object, ok := value.(*openuilang.Object); ok {
		if inner, exists := object.Get("value"); exists {
			return inner
		}
	}
	return value
}

func (d *islandDimension) add(value any) bool {
	value = unwrapIslandValue(value)
	key := islandValueKey(value)
	for _, existing := range d.keys {
		if existing == key {
			return false
		}
	}
	d.keys = append(d.keys, key)
	d.values = append(d.values, value)
	return true
}

func (d *islandDimension) index(value any) int {
	key := islandValueKey(unwrapIslandValue(value))
	for i, existing := range d.keys {
		if existing == key {
			return i
		}
	}
	return -1
}

func sliderDomain(el *openuilang.Element) ([]any, bool) {
	minimum, minOK := finiteNumber(property(el.Props, "min"))
	maximum, maxOK := finiteNumber(property(el.Props, "max"))
	step, stepOK := finiteNumber(property(el.Props, "step"))
	if !stepOK || step <= 0 {
		step = 1
	}
	if !minOK || !maxOK || maximum < minimum || step <= 0 {
		return nil, false
	}
	count := int(math.Floor((maximum-minimum)/step+1e-9)) + 1
	if count < 1 || count > 25 {
		return nil, false
	}
	precision := 0
	stepText := strconv.FormatFloat(step, 'f', -1, 64)
	if dot := strings.IndexByte(stepText, '.'); dot >= 0 {
		precision = len(stepText) - dot - 1
	}
	factor := math.Pow10(precision)
	values := make([]any, 0, count)
	for i := 0; i < count; i++ {
		value := minimum + float64(i)*step
		value = math.Round(value*factor) / factor
		if value > maximum+step*1e-9 {
			break
		}
		values = append(values, value)
	}
	return values, true
}

func chapterPrefixForIsland(id string) string {
	if cut := strings.LastIndex(id, "-i"); cut > 0 {
		return id[:cut]
	}
	return "dr"
}

// buildReactiveIsland compiles one reactive Source into static-first islands.
//
// The state space is split per view (ADR 0008 D2; #38): dimensions are grouped by
// the controls and child regions they actually affect, so two independent
// reactive views inside the same Source never multiply each other past the
// 64-combination cap. A single view that still exceeds the cap degrades to a
// static, fully readable render rather than a broken one.
func buildReactiveIsland(id string, defaultSource *openuilang.Element, defaultSession *openuilang.Session, evaluate islandEvaluator, images *imageTransformer, noJS bool, popoverSeq *int) (islandResult, error) {
	var controls []*openuilang.Element
	var actions []*openuilang.Element
	walkIslandElements(defaultSource, func(el *openuilang.Element) {
		if _, ok := bindingForControl(el); ok {
			controls = append(controls, el)
		}
		if _, ok := reactiveAction(el); ok {
			actions = append(actions, el)
		}
	})
	if len(controls) == 0 && len(actions) == 0 {
		return islandResult{}, nil
	}
	var dims []*islandDimension
	dimByTarget := map[string]int{}
	ensureDim := func(target string) *islandDimension {
		if index, ok := dimByTarget[target]; ok {
			return dims[index]
		}
		dim := &islandDimension{target: target}
		dimByTarget[target] = len(dims)
		dims = append(dims, dim)
		return dim
	}
	for _, control := range controls {
		binding, _ := bindingForControl(control)
		dim := ensureDim(binding.Target)
		switch control.Type {
		case "Slider":
			values, ok := sliderDomain(control)
			if !ok {
				return degradeIsland(id, defaultSource, defaultSession, controls, actions, dims, dimByTarget, images, popoverSeq, "slider exceeds 25 discrete values"), nil
			}
			for _, value := range values {
				dim.add(value)
			}
		case "Checkbox":
			dim.values, dim.keys = nil, nil
			dim.add(false)
			dim.add(true)
		default:
			for _, choice := range genChoices(property(control.Props, "options")) {
				dim.add(choice.value)
			}
		}
	}
	for _, action := range actions {
		plan, _ := reactiveAction(action)
		for _, step := range plan.Steps {
			if step.Type == "set" {
				ensureDim(step.Target)
			}
			for _, target := range step.Targets {
				ensureDim(target)
			}
		}
	}
	for _, dim := range dims {
		value, _ := defaultSession.Get(dim.target)
		dim.add(value)
	}

	degrade := func(reason string) (islandResult, error) {
		return degradeIsland(id, defaultSource, defaultSession, controls, actions, dims, dimByTarget, images, popoverSeq, reason), nil
	}
	if noJS {
		return staticIsland(id, defaultSource, defaultSession, controls, actions, dims, dimByTarget, images, false, popoverSeq), nil
	}
	actionIDs := make(map[*openuilang.Element]string, len(actions))
	for i, action := range actions {
		actionIDs[action] = "a" + strconv.Itoa(i)
	}

	// Per-view state-space splitting: group dimensions by the child regions and
	// actions they actually affect. One view keeps the legacy island markup.
	views, partitionErr := partitionIslandViews(id, defaultSource, defaultSession, dims, dimByTarget, controls, actions, evaluate, images, popoverSeq)
	if partitionErr != nil {
		return degrade(partitionErr.Error())
	}
	if len(views) == 1 {
		return buildSingleViewIsland(id, defaultSource, defaultSession, controls, actions, dims, dimByTarget, images, popoverSeq, evaluate, actionIDs)
	}
	return buildSplitIsland(id, defaultSource, defaultSession, controls, actions, dims, dimByTarget, views, images, popoverSeq, evaluate, actionIDs)
}

// buildSingleViewIsland keeps the pre-#38 markup for a Source with one reactive
// view: controls, one output region, one template per state.
func buildSingleViewIsland(id string, defaultSource *openuilang.Element, defaultSession *openuilang.Session, controls, actions []*openuilang.Element, dims []*islandDimension, dimByTarget map[string]int, images *imageTransformer, popoverSeq *int, evaluate islandEvaluator, actionIDs map[*openuilang.Element]string) (islandResult, error) {
	degrade := func(reason string) (islandResult, error) {
		return degradeIsland(id, defaultSource, defaultSession, controls, actions, dims, dimByTarget, images, popoverSeq, reason), nil
	}
	product := func() int {
		total := 1
		for _, dim := range dims {
			if len(dim.values) == 0 {
				return 0
			}
			if total > MaxIslandStates/len(dim.values) {
				return MaxIslandStates + 1
			}
			total *= len(dim.values)
		}
		return total
	}
	var states []islandState
	for restart := 0; restart < MaxIslandStates+1; restart++ {
		if product() > MaxIslandStates {
			return degrade("action expansion exceeds 64")
		}
		states = states[:0]
		tuples := enumerateIslandTuples(dims, 0, nil)
		domainAdded := false
		for _, tuple := range tuples {
			state := islandState{values: append([]any(nil), tuple...), transitions: map[string]string{}}
			state.key = islandTupleKey(dims, tuple)
			values := islandValueMap(dims, tuple)
			source, _, err := evaluate(values)
			if err != nil || source == nil {
				return degrade("reactive evaluation failed")
			}
			var stateActions []*openuilang.Element
			walkIslandElements(source, func(el *openuilang.Element) {
				if _, ok := reactiveAction(el); ok {
					stateActions = append(stateActions, el)
				}
			})
			for i, action := range stateActions {
				if i >= len(actions) {
					break
				}
				plan, _ := reactiveAction(action)
				_, actionSession, err := evaluate(values)
				if err != nil || actionSession == nil {
					return degrade("reactive action evaluation failed")
				}
				actionSession.Trigger("", "", plan)
				next := make([]any, len(dims))
				for j, dim := range dims {
					value, _ := actionSession.Get(dim.target)
					next[j] = unwrapIslandValue(value)
					if dim.add(next[j]) {
						domainAdded = true
					}
				}
				if !domainAdded {
					state.transitions[actionIDs[actions[i]]] = islandTupleKey(dims, next)
				}
			}
			states = append(states, state)
		}
		if !domainAdded {
			break
		}
		if restart == MaxIslandStates {
			return degrade("action expansion did not converge")
		}
	}
	sort.SliceStable(states, func(i, j int) bool { return states[i].key < states[j].key })

	view := &islandView{id: id, enabled: true, controls: map[*openuilang.Element]islandControlInfo{}, actions: actionIDs}
	populateIslandControlInfo(view, controls, dims, dimByTarget, defaultSession)
	var templatesBuf strings.Builder
	for i := range states {
		values := islandValueMap(dims, states[i].values)
		source, session, err := evaluate(values)
		if err != nil || source == nil {
			return degrade("reactive rendering failed")
		}
		renderer := &genuiRenderer{images: images, session: session, island: view, skipControls: true, popoverSeq: popoverSeq, popoverPrefix: chapterPrefixForIsland(id)}
		content, err := renderer.renderNodeList(property(source.Props, "children"), false)
		if err != nil {
			return islandResult{}, err
		}
		states[i].html = content
		templatesBuf.WriteString(`<template data-island="` + id + `" data-state="` + states[i].key + `">` + content + `</template>`)
		actionNames := make([]string, 0, len(states[i].transitions))
		for action := range states[i].transitions {
			actionNames = append(actionNames, action)
		}
		sort.Strings(actionNames)
		for _, action := range actionNames {
			target := states[i].transitions[action]
			templatesBuf.WriteString(`<span hidden data-island-transition="` + id + `" data-action="` + action + `" data-from="` + states[i].key + `" data-to="` + target + `"></span>`)
		}
		if templatesBuf.Len() > MaxIslandBytes {
			return degrade("serialized templates exceed 128 KiB")
		}
	}
	controlsHTML, err := renderIslandControls(defaultSource, defaultSession, controls, actions, view, images, popoverSeq)
	if err != nil {
		return islandResult{}, err
	}
	defaultTuple := make([]any, len(dims))
	for i, dim := range dims {
		value, _ := defaultSession.Get(dim.target)
		defaultTuple[i] = unwrapIslandValue(value)
	}
	defaultKey := islandTupleKey(dims, defaultTuple)
	defaultSourceState, defaultStateSession, err := evaluate(islandValueMap(dims, defaultTuple))
	if err != nil || defaultSourceState == nil {
		return degrade("default state evaluation failed")
	}
	defaultRenderer := &genuiRenderer{images: images, session: defaultStateSession, island: view, skipControls: true, popoverSeq: popoverSeq, popoverPrefix: chapterPrefixForIsland(id)}
	defaultHTML, err := defaultRenderer.renderNodeList(property(defaultSourceState.Props, "children"), false)
	if err != nil {
		return islandResult{}, err
	}
	var out strings.Builder
	out.WriteString(`<div class="dr-island" data-island="` + id + `" data-state="` + defaultKey + `">`)
	out.WriteString(`<div class="dr-island-controls">` + controlsHTML + `</div>`)
	out.WriteString(`<div class="dr-island-output" data-island="` + id + `" data-state="` + defaultKey + `">` + defaultHTML + `</div>`)
	out.WriteString(templatesBuf.String())
	out.WriteString(`</div>`)
	result := islandResult{reactive: true, html: out.String()}
	return result, nil
}

// islandViewSpec is one independent reactive view of a Source: the dimensions it
// owns, the child nodes it re-renders, and its controls and actions.
type islandViewSpec struct {
	dimIndex []int
	nodes    []int
	controls []*openuilang.Element
	actions  []*openuilang.Element
}

// partitionIslandViews groups dimensions and child regions into independent
// views. A region belongs to every dimension whose alternate value changes its
// rendered HTML; a dimension that shares a node or an action with another is
// merged, so a view is always self-consistent.
func partitionIslandViews(id string, source *openuilang.Element, session *openuilang.Session, dims []*islandDimension, dimByTarget map[string]int, controls, actions []*openuilang.Element, evaluate islandEvaluator, images *imageTransformer, popoverSeq *int) ([]islandViewSpec, error) {
	children := evaluatedChildren(source)
	if len(children) == 0 {
		return nil, nil
	}
	defaults := make(map[string]any, len(dims))
	for _, dim := range dims {
		value, _ := session.Get(dim.target)
		defaults[dim.target] = unwrapIslandValue(value)
	}
	probe := &islandView{id: id, enabled: true, controls: map[*openuilang.Element]islandControlInfo{}, actions: map[*openuilang.Element]string{}}
	defaultHTML, err := renderChildrenAt(evaluate, defaults, children, probe, images, popoverSeq, id)
	if err != nil {
		return nil, fmt.Errorf("reactive evaluation failed")
	}
	uf := newIslandUnionFind(len(dims))
	for _, action := range actions {
		plan, _ := reactiveAction(action)
		coupled := make([]int, 0, 2)
		for _, step := range plan.Steps {
			if step.Type == "set" {
				if index, ok := dimByTarget[step.Target]; ok {
					coupled = append(coupled, index)
				}
			}
			for _, target := range step.Targets {
				if index, ok := dimByTarget[target]; ok {
					coupled = append(coupled, index)
				}
			}
		}
		for i := 1; i < len(coupled); i++ {
			uf.union(coupled[0], coupled[i])
		}
	}
	dependencies := make([]map[int]bool, len(children))
	for index := range children {
		dependencies[index] = map[int]bool{}
	}
	for dimIndex, dim := range dims {
		alternate, ok := alternateIslandValue(dim)
		if !ok {
			continue
		}
		values := make(map[string]any, len(defaults))
		for target, value := range defaults {
			values[target] = value
		}
		values[dim.target] = alternate
		html, err := renderChildrenAt(evaluate, values, children, probe, images, popoverSeq, id)
		if err != nil {
			return nil, fmt.Errorf("reactive evaluation failed")
		}
		if len(html) != len(defaultHTML) {
			// The evaluator restructured the tree, so the dependency map cannot be
			// trusted: keep every dimension in one view and let the product cap
			// decide, instead of guessing at a split.
			for i := 1; i < len(dims); i++ {
				uf.union(0, i)
			}
			break
		}
		for nodeIndex := range children {
			if html[nodeIndex] != defaultHTML[nodeIndex] {
				dependencies[nodeIndex][dimIndex] = true
			}
		}
	}
	for nodeIndex := range children {
		first := -1
		for dimIndex := range dependencies[nodeIndex] {
			if first < 0 {
				first = dimIndex
				continue
			}
			uf.union(first, dimIndex)
		}
	}
	// A child region belongs to exactly one view only if its views never
	// interleave; merge the views that do, so reading order is preserved.
	roots := make([]int, len(children))
	for i := range roots {
		roots[i] = -1
	}
	for nodeIndex := range children {
		first := -1
		for dimIndex := range dependencies[nodeIndex] {
			if first < 0 {
				first = dimIndex
				continue
			}
		}
		if first >= 0 {
			roots[nodeIndex] = uf.find(first)
		}
	}
	for changed := true; changed; {
		changed = false
		seen := map[int]bool{}
		last := -1
		for nodeIndex := range children {
			if roots[nodeIndex] < 0 {
				continue
			}
			root := uf.find(roots[nodeIndex])
			if root != last && seen[root] && last >= 0 {
				uf.union(root, last)
				changed = true
			}
			seen[root] = true
			last = root
			roots[nodeIndex] = root
		}
	}
	specByRoot := map[int]*islandViewSpec{}
	order := make([]int, 0, len(dims))
	for nodeIndex := range children {
		root := roots[nodeIndex]
		if root < 0 {
			continue
		}
		root = uf.find(root)
		spec, ok := specByRoot[root]
		if !ok {
			spec = &islandViewSpec{}
			specByRoot[root] = spec
			order = append(order, root)
		}
		spec.nodes = append(spec.nodes, nodeIndex)
	}
	for dimIndex := range dims {
		root := uf.find(dimIndex)
		spec, ok := specByRoot[root]
		if !ok {
			if len(order) == 0 {
				continue
			}
			spec = specByRoot[order[0]]
			root = order[0]
		}
		spec.dimIndex = append(spec.dimIndex, dimIndex)
	}
	for _, control := range controls {
		binding, _ := bindingForControl(control)
		index, ok := dimByTarget[binding.Target]
		if !ok || len(order) == 0 {
			continue
		}
		specByRoot[uf.find(index)].controls = append(specByRoot[uf.find(index)].controls, control)
	}
	for _, action := range actions {
		plan, _ := reactiveAction(action)
		root := -1
		for _, step := range plan.Steps {
			for _, target := range append([]string{step.Target}, step.Targets...) {
				if index, ok := dimByTarget[target]; ok {
					root = uf.find(index)
					break
				}
			}
			if root >= 0 {
				break
			}
		}
		if root < 0 || len(order) == 0 {
			continue
		}
		spec := specByRoot[root]
		if spec == nil {
			spec = specByRoot[order[0]]
		}
		spec.actions = append(spec.actions, action)
	}
	views := make([]islandViewSpec, 0, len(order))
	for _, root := range order {
		spec := specByRoot[root]
		if spec == nil || len(spec.dimIndex) == 0 {
			continue
		}
		views = append(views, *spec)
	}
	if len(views) == 0 {
		// No child region visibly depends on a dimension (the value may still
		// reach a control's own state or a sanitized attribute), so keep the
		// conservative single-view island rather than guessing a split.
		all := islandViewSpec{}
		for index := range dims {
			all.dimIndex = append(all.dimIndex, index)
		}
		for index := range children {
			all.nodes = append(all.nodes, index)
		}
		return []islandViewSpec{all}, nil
	}
	return views, nil
}

// buildSplitIsland renders one independent island per reactive view while
// keeping the unchanging regions as plain static markup in reading order.
func buildSplitIsland(id string, defaultSource *openuilang.Element, defaultSession *openuilang.Session, controls, actions []*openuilang.Element, dims []*islandDimension, dimByTarget map[string]int, views []islandViewSpec, images *imageTransformer, popoverSeq *int, evaluate islandEvaluator, actionIDs map[*openuilang.Element]string) (islandResult, error) {
	degrade := func(reason string) (islandResult, error) {
		return degradeIsland(id, defaultSource, defaultSession, controls, actions, dims, dimByTarget, images, popoverSeq, reason), nil
	}
	children := evaluatedChildren(defaultSource)
	defaults := make(map[string]any, len(dims))
	for _, dim := range dims {
		value, _ := defaultSession.Get(dim.target)
		defaults[dim.target] = unwrapIslandValue(value)
	}
	probe := &islandView{id: id, enabled: true, controls: map[*openuilang.Element]islandControlInfo{}, actions: map[*openuilang.Element]string{}}
	staticHTML, err := renderChildrenAt(evaluate, defaults, children, probe, images, popoverSeq, id)
	if err != nil {
		return degrade("reactive evaluation failed")
	}
	owner := make([]int, len(children))
	for i := range owner {
		owner[i] = -1
	}
	for viewIndex, view := range views {
		for _, node := range view.nodes {
			if node >= 0 && node < len(owner) {
				owner[node] = viewIndex
			}
		}
	}
	var out strings.Builder
	out.WriteString(`<div class="dr-island dr-island-split" data-island="` + id + `" data-island-views="` + strconv.Itoa(len(views)) + `">`)
	emitted := make([]bool, len(views))
	for node := range children {
		viewIndex := owner[node]
		if viewIndex < 0 {
			out.WriteString(staticHTML[node])
			continue
		}
		if emitted[viewIndex] {
			continue
		}
		emitted[viewIndex] = true
		region, err := renderIslandView(id, viewIndex, views[viewIndex], dims, defaults, children, defaultSource, defaultSession, controls, actions, images, popoverSeq, evaluate, actionIDs)
		if err != nil {
			return degrade(err.Error())
		}
		out.WriteString(region)
	}
	out.WriteString(`</div>`)
	return islandResult{reactive: true, html: out.String()}, nil
}

// renderIslandView renders one independent island region.
func renderIslandView(id string, viewIndex int, spec islandViewSpec, dims []*islandDimension, defaults map[string]any, children []any, defaultSource *openuilang.Element, defaultSession *openuilang.Session, controls, actions []*openuilang.Element, images *imageTransformer, popoverSeq *int, evaluate islandEvaluator, actionIDs map[*openuilang.Element]string) (string, error) {
	regionID := id + "-r" + strconv.Itoa(viewIndex)
	var viewDims []*islandDimension
	localDimByTarget := map[string]int{}
	for local, global := range spec.dimIndex {
		viewDims = append(viewDims, dims[global])
		localDimByTarget[dims[global].target] = local
	}
	product := 1
	for _, dim := range viewDims {
		if len(dim.values) == 0 {
			return "", fmt.Errorf("reactive view %q has no value", regionID)
		}
		if product > MaxIslandStates/len(dim.values) {
			return "", fmt.Errorf("reactive view %q exceeds 64 states", regionID)
		}
		product *= len(dim.values)
	}
	view := &islandView{id: regionID, enabled: true, controls: map[*openuilang.Element]islandControlInfo{}, actions: map[*openuilang.Element]string{}}
	for _, action := range spec.actions {
		if actionID, ok := actionIDs[action]; ok {
			view.actions[action] = actionID
		}
	}
	for _, control := range spec.controls {
		binding, _ := bindingForControl(control)
		index, ok := localDimByTarget[binding.Target]
		if !ok {
			continue
		}
		dim := viewDims[index]
		info := islandControlInfo{dimension: index, selected: dim.index(defaults[binding.Target])}
		for _, value := range dim.values {
			info.values = append(info.values, showGenValue(value))
		}
		if control.Type != "Slider" && control.Type != "Checkbox" {
			for _, choice := range genChoices(property(control.Props, "options")) {
				info.indices = append(info.indices, dim.index(choice.value))
			}
		}
		view.controls[control] = info
	}
	var templates strings.Builder
	for attempt := 0; attempt <= MaxIslandStates; attempt++ {
		templates.Reset()
		domainAdded := false
		for _, tuple := range enumerateIslandTuples(viewDims, 0, nil) {
			values := make(map[string]any, len(defaults))
			for target, value := range defaults {
				values[target] = value
			}
			for local, dim := range viewDims {
				values[dim.target] = tuple[local]
			}
			rendered, err := renderChildrenAt(evaluate, values, children, view, images, popoverSeq, regionID)
			if err != nil || len(rendered) != len(children) {
				return "", fmt.Errorf("reactive evaluation failed")
			}
			var content strings.Builder
			for _, node := range spec.nodes {
				if node >= 0 && node < len(rendered) {
					content.WriteString(rendered[node])
				}
			}
			key := islandTupleKey(viewDims, tuple)
			templates.WriteString(`<template data-island="` + regionID + `" data-state="` + key + `">` + content.String() + `</template>`)
			for _, action := range spec.actions {
				actionID := actionIDs[action]
				plan, _ := reactiveAction(action)
				_, actionSession, err := evaluate(values)
				if err != nil || actionSession == nil {
					return "", fmt.Errorf("reactive action evaluation failed")
				}
				actionSession.Trigger("", "", plan)
				next := make([]any, len(viewDims))
				for local, dim := range viewDims {
					value, _ := actionSession.Get(dim.target)
					next[local] = unwrapIslandValue(value)
					if dim.add(next[local]) {
						domainAdded = true
					}
				}
				nextKey := islandTupleKey(viewDims, next)
				templates.WriteString(`<span hidden data-island-transition="` + regionID + `" data-action="` + actionID + `" data-from="` + key + `" data-to="` + nextKey + `"></span>`)
			}
			if templates.Len() > MaxIslandBytes {
				return "", fmt.Errorf("serialized templates exceed 128 KiB")
			}
		}
		if !domainAdded {
			break
		}
		if attempt == MaxIslandStates {
			return "", fmt.Errorf("reactive view %q action expansion did not converge", regionID)
		}
	}
	controlsHTML, err := renderIslandControls(defaultSource, defaultSession, spec.controls, spec.actions, view, images, popoverSeq)
	if err != nil {
		return "", err
	}
	defaultTuple := make([]any, len(viewDims))
	for local, dim := range viewDims {
		defaultTuple[local] = defaults[dim.target]
	}
	defaultKey := islandTupleKey(viewDims, defaultTuple)
	rendered, err := renderChildrenAt(evaluate, defaults, children, view, images, popoverSeq, regionID)
	if err != nil {
		return "", fmt.Errorf("reactive evaluation failed")
	}
	var defaultHTML strings.Builder
	for _, node := range spec.nodes {
		if node >= 0 && node < len(rendered) {
			defaultHTML.WriteString(rendered[node])
		}
	}
	var out strings.Builder
	out.WriteString(`<div class="dr-island-region" data-island-region="` + regionID + `">`)
	out.WriteString(`<div class="dr-island-controls">` + controlsHTML + `</div>`)
	out.WriteString(`<div class="dr-island-output" data-island="` + regionID + `" data-state="` + defaultKey + `">` + defaultHTML.String() + `</div>`)
	out.WriteString(templates.String())
	out.WriteString(`</div>`)
	return out.String(), nil
}

// renderChildrenAt renders every child of an evaluated Source, one string per
// child, so a dependency diff can assign regions to views.
func renderChildrenAt(evaluate islandEvaluator, values map[string]any, children []any, view *islandView, images *imageTransformer, popoverSeq *int, prefix string) ([]string, error) {
	source, session, err := evaluate(values)
	if err != nil || source == nil || session == nil {
		return nil, fmt.Errorf("reactive evaluation failed")
	}
	evaluated := evaluatedChildren(source)
	if len(evaluated) != len(children) {
		return nil, fmt.Errorf("reactive evaluation changed the node count")
	}
	renderer := &genuiRenderer{images: images, session: session, island: view, skipControls: true, popoverSeq: popoverSeq, popoverPrefix: chapterPrefixForIsland(prefix)}
	out := make([]string, len(evaluated))
	for index, child := range evaluated {
		rendered, err := renderer.renderNode(child, false)
		if err != nil {
			return nil, err
		}
		out[index] = rendered
	}
	return out, nil
}

// evaluatedChildren returns a Source's children as a slice.
func evaluatedChildren(source *openuilang.Element) []any {
	if source == nil {
		return nil
	}
	switch children := property(source.Props, "children").(type) {
	case []any:
		return children
	case nil:
		return nil
	default:
		return []any{children}
	}
}

// alternateIslandValue picks a non-default value to probe a dimension's effect.
func alternateIslandValue(dim *islandDimension) (any, bool) {
	for _, value := range dim.values {
		if dim.index(value) != 0 {
			return value, true
		}
	}
	if len(dim.values) > 1 {
		return dim.values[len(dim.values)-1], true
	}
	return nil, false
}

// islandUnionFind is a tiny disjoint-set over dimension indices.
type islandUnionFind struct {
	parent []int
}

func newIslandUnionFind(size int) *islandUnionFind {
	parent := make([]int, size)
	for i := range parent {
		parent[i] = i
	}
	return &islandUnionFind{parent: parent}
}

func (u *islandUnionFind) find(index int) int {
	for u.parent[index] != index {
		u.parent[index] = u.parent[u.parent[index]]
		index = u.parent[index]
	}
	return index
}

func (u *islandUnionFind) union(a, b int) {
	if a < 0 || b < 0 || a >= len(u.parent) || b >= len(u.parent) {
		return
	}
	rootA, rootB := u.find(a), u.find(b)
	if rootA == rootB {
		return
	}
	if rootA < rootB {
		u.parent[rootB] = rootA
	} else {
		u.parent[rootA] = rootB
	}
}

func enumerateIslandTuples(dims []*islandDimension, index int, prefix []any) [][]any {
	if index == len(dims) {
		return [][]any{append([]any(nil), prefix...)}
	}
	var out [][]any
	for _, value := range dims[index].values {
		out = append(out, enumerateIslandTuples(dims, index+1, append(prefix, value))...)
	}
	return out
}

func islandTupleKey(dims []*islandDimension, values []any) string {
	parts := make([]string, len(dims))
	for i, dim := range dims {
		index := dim.index(values[i])
		if index < 0 {
			index = 0
		}
		parts[i] = strconv.Itoa(index)
	}
	return strings.Join(parts, ".")
}

func islandValueMap(dims []*islandDimension, values []any) map[string]any {
	out := make(map[string]any, len(dims))
	for i, dim := range dims {
		out[dim.target] = values[i]
	}
	return out
}

func populateIslandControlInfo(view *islandView, controls []*openuilang.Element, dims []*islandDimension, dimByTarget map[string]int, session *openuilang.Session) {
	for _, control := range controls {
		binding, _ := bindingForControl(control)
		dimension := dimByTarget[binding.Target]
		dim := dims[dimension]
		value, _ := session.Get(binding.Target)
		if len(dim.values) == 0 {
			dim.add(value)
		}
		info := islandControlInfo{dimension: dimension, selected: dim.index(value)}
		for _, value := range dim.values {
			info.values = append(info.values, showGenValue(value))
		}
		switch control.Type {
		case "Slider", "Checkbox":
		default:
			for _, choice := range genChoices(property(control.Props, "options")) {
				info.indices = append(info.indices, dim.index(choice.value))
			}
		}
		view.controls[control] = info
	}
}

func renderIslandControls(source *openuilang.Element, session *openuilang.Session, controls, actions []*openuilang.Element, view *islandView, images *imageTransformer, popoverSeq *int) (string, error) {
	renderer := &genuiRenderer{images: images, session: session, island: view, disableControls: !view.enabled, popoverSeq: popoverSeq, popoverPrefix: chapterPrefixForIsland(view.id)}
	var out strings.Builder
	for _, control := range controls {
		rendered, err := renderer.renderNode(control, false)
		if err != nil {
			return "", err
		}
		out.WriteString(rendered)
	}
	for _, action := range actions {
		rendered, err := renderer.renderNode(action, false)
		if err != nil {
			return "", err
		}
		out.WriteString(rendered)
	}
	return out.String(), nil
}

func staticIsland(id string, source *openuilang.Element, session *openuilang.Session, controls, actions []*openuilang.Element, dims []*islandDimension, dimByTarget map[string]int, images *imageTransformer, enabled bool, popoverSeq *int) islandResult {
	view := &islandView{id: id, enabled: enabled, controls: map[*openuilang.Element]islandControlInfo{}, actions: map[*openuilang.Element]string{}}
	for i, action := range actions {
		view.actions[action] = "a" + strconv.Itoa(i)
	}
	populateIslandControlInfo(view, controls, dims, dimByTarget, session)
	controlsHTML, controlErr := renderIslandControls(source, session, controls, actions, view, images, popoverSeq)
	renderer := &genuiRenderer{images: images, session: session, island: view, skipControls: true, disableControls: !enabled, popoverSeq: popoverSeq, popoverPrefix: chapterPrefixForIsland(id)}
	content, renderErr := renderer.renderNodeList(property(source.Props, "children"), false)
	if controlErr != nil || renderErr != nil {
		return islandResult{reactive: true, html: `<span class="dr-caption">Interactive view unavailable</span>`}
	}
	defaultValues := make([]any, len(dims))
	for i, dim := range dims {
		value, _ := session.Get(dim.target)
		defaultValues[i] = value
	}
	key := islandTupleKey(dims, defaultValues)
	return islandResult{reactive: true, html: `<div class="dr-island" data-island="` + id + `" data-state="` + key + `"><div class="dr-island-controls">` + controlsHTML + `</div><div class="dr-island-output" data-island="` + id + `" data-state="` + key + `">` + content + `</div></div>`}
}

func degradeIsland(id string, source *openuilang.Element, session *openuilang.Session, controls, actions []*openuilang.Element, dims []*islandDimension, dimByTarget map[string]int, images *imageTransformer, popoverSeq *int, reason string) islandResult {
	result := staticIsland(id, source, session, controls, actions, dims, dimByTarget, images, false, popoverSeq)
	result.reactive = true
	result.warnings = []string{fmt.Sprintf("REACTIVE_STATE_EXPLOSION: %s: %s", id, reason)}
	return result
}
