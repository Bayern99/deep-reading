package viz

import (
	"fmt"
	"html"
	"math"
	"sort"
	"strings"
)

// Diagram is DeepRead's declarative relation graph (ADR 0008 §10). The host
// declares nodes, edges, and groups only: there are no host coordinates, and no
// layout engine outside this file. Feedback edges are kept on a dedicated side
// lane so a cycle never has to be deleted for space.
type Diagram struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Note      string   `json:"note"`
	Source    string   `json:"source"`
	Strategy  Strategy `json:"strategy"`
	Direction string   // right (default) | down
	Height    float64  `json:"height"`
	Nodes     []DNode  `json:"nodes"`
	Edges     []DEdge  `json:"edges"`
	Groups    []DGroup `json:"groups"`
}

// DNode is one declared node.
type DNode struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	ClaimID string   `json:"claimId"`
	Group   string   `json:"group"`
	Value   *float64 `json:"value"`
}

// DEdge is one declared relation. Kind is one of sequence, causal, feedback,
// composition, contrast, before_after, flow; Value carries a flow quantity for
// conservation checking.
type DEdge struct {
	ID      string   `json:"id"`
	From    string   `json:"from"`
	To      string   `json:"to"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"`
	ClaimID string   `json:"claimId"`
	Value   *float64 `json:"value"`
}

// DGroup is one declared grouping band.
type DGroup struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Node kinds accepted by the grammar.
const (
	EdgeSequence    = "sequence"
	EdgeCausal      = "causal"
	EdgeFeedback    = "feedback"
	EdgeComposition = "composition"
	EdgeContrast    = "contrast"
	EdgeBeforeAfter = "before_after"
	EdgeFlow        = "flow"
)

// CompileDiagram lays out and compiles one declarative diagram. It never invents
// a node, drops an edge, or accepts a host coordinate. A responsive diagram
// compiles twice: a vertical stack for the phone column and a layered graph for
// the desktop column, each measured on its own.
func CompileDiagram(diagram Diagram, labels Labels, opts CompileOptions) (CompiledDiagram, Diagnostics) {
	labels = labels.withDefaults()
	if diagnostics := validateDiagram(diagram); !diagnostics.Empty() {
		return CompiledDiagram{}, diagnostics
	}
	if flowIssues := checkFlowConservation(diagram); len(flowIssues) > 0 {
		return CompiledDiagram{}, Diagnostics{Issues: flowIssues}
	}
	if strings.TrimSpace(string(diagram.Strategy)) != "" {
		if _, ok := ParseStrategy(string(diagram.Strategy)); !ok {
			return CompiledDiagram{}, Diagnostics{Issues: []Issue{{
				Code: "DIAGRAM_STRATEGY_INVALID", Figure: diagram.ID,
				Detail: fmt.Sprintf("narrow-screen strategy %q is not one of reflow, vertical, scroll_with_overview, summary_expand", diagram.Strategy),
				Hint:   "Declare an explicit strategy so 360/390px behaviour is decided in Go.",
			}}}
		}
	}
	strategy := diagram.Strategy
	if strategy == "" {
		strategy = StrategyReflow
	}
	direction := strings.ToLower(strings.TrimSpace(diagram.Direction))
	if direction == "" {
		direction = "right"
	}
	if direction != "right" && direction != "down" {
		return CompiledDiagram{}, Diagnostics{Issues: []Issue{{
			Code: "DIAGRAM_DIRECTION_INVALID", Figure: diagram.ID,
			Detail: fmt.Sprintf("direction %q is not right or down", diagram.Direction),
			Hint:   "Use right for a horizontal layered graph or down for a vertical reflow.",
		}}}
	}
	// A phone column cannot hold several columns of measured boxes, so a
	// responsive graph stacks downward while keeping every edge and endpoint.
	narrowDirection := direction
	if !strategy.PreservesIntrinsicWidth() {
		narrowDirection = "down"
	}
	narrowSVG, narrowWidth, narrowHeight, layout, diagnostics := compileDiagramSVG(diagram, labels, narrowDirection, strategy, 0, opts, "n")
	if !diagnostics.Empty() {
		return CompiledDiagram{}, diagnostics
	}
	compiled := CompiledDiagram{
		FigureID:  diagram.ID,
		SVG:       narrowSVG,
		Width:     int(math.Round(narrowWidth)),
		Height:    int(math.Round(narrowHeight)),
		Strategy:  strategy,
		Direction: narrowDirection,
		Nodes:     append([]DNode(nil), diagram.Nodes...),
		Edges:     append([]DEdge(nil), diagram.Edges...),
		Groups:    append([]DGroup(nil), diagram.Groups...),
		LayerOf:   layout.layerOf,
	}
	for _, edge := range diagram.Edges {
		if layout.feedback[edge.ID] {
			compiled.Feedback = append(compiled.Feedback, edge)
		}
	}
	compiled.Table = diagramTable(diagram, labels, layout)
	compiled.Columns = columnsText(compiled.Table)
	compiled.Rows = rowsText(compiled.Table)
	if strategy.PreservesIntrinsicWidth() {
		return compiled, Diagnostics{}
	}
	wideSVG, wideWidth, wideHeight, _, diagnostics := compileDiagramSVG(diagram, labels, direction, strategy, 600, opts, "w")
	if !diagnostics.Empty() {
		return CompiledDiagram{}, diagnostics
	}
	compiled.WideSVG = wideSVG
	compiled.WideWidth = int(math.Round(wideWidth))
	compiled.WideHeight = int(math.Round(wideHeight))
	return compiled, Diagnostics{}
}

// compileDiagramSVG lays out one budget, renders it, and runs the geometry gate.
func compileDiagramSVG(diagram Diagram, labels Labels, direction string, strategy Strategy, minViewport float64, opts CompileOptions, variant string) (string, float64, float64, *diagramLayout, Diagnostics) {
	layout := planDiagram(diagram, labels, direction)
	svg, err := renderDiagram(diagram, layout, labels, direction, strategy, minViewport, variant)
	if err != nil {
		return "", 0, 0, layout, Diagnostics{Issues: []Issue{{
			Code: "DIAGRAM_COMPILE_FAILED", Figure: diagram.ID, Detail: err.Error(),
			Hint: "Repair the declaration; the layout engine never guesses a coordinate.",
		}}}
	}
	width, height := math.Max(layout.width, 220), math.Max(layout.height, 120)
	geometry, ok := ParseSVG(svg)
	if !ok {
		return "", 0, 0, layout, Diagnostics{Issues: []Issue{{
			Code: CodeNoViewBox, Figure: diagram.ID, Detail: "the compiled diagram has no viewBox",
			Hint: "Recompile the diagram; the SVG compiler always declares one.",
		}}}
	}
	geometry.FigureID = diagram.ID
	geometry.Strategy = strategy
	geometry.MinViewport = minViewport
	if diagnostics := Check(geometry, figureGeometryOptions(strategy, opts)); !diagnostics.Empty() {
		for index := range diagnostics.Issues {
			diagnostics.Issues[index].Figure = diagram.ID
		}
		return "", 0, 0, layout, diagnostics
	}
	return svg, width, height, layout, Diagnostics{}
}

// CompiledDiagram is the deterministic output of one diagram.
type CompiledDiagram struct {
	FigureID   string
	SVG        string
	Width      int
	Height     int
	Strategy   Strategy
	Direction  string
	WideSVG    string
	WideWidth  int
	WideHeight int
	Nodes      []DNode
	Edges      []DEdge
	Feedback   []DEdge
	Groups     []DGroup
	Table      TableSpec
	Columns    []string
	Rows       [][]string
	LayerOf    map[string]int
}

func validateDiagram(diagram Diagram) Diagnostics {
	issues := make([]Issue, 0)
	add := func(code, mark, claim, detail, hint string) {
		issues = append(issues, Issue{Code: code, Figure: diagram.ID, Mark: mark, ClaimID: claim, Detail: detail, Hint: hint})
	}
	if len(diagram.Nodes) == 0 {
		add("DIAGRAM_EMPTY", diagram.ID, "", "the diagram declares no node",
			"Declare at least two nodes; a relation graph needs endpoints.")
		return Diagnostics{Issues: issues}
	}
	seen := map[string]bool{}
	for _, node := range diagram.Nodes {
		id := strings.TrimSpace(node.ID)
		if id == "" {
			add("DIAGRAM_NODE_ID_MISSING", "", node.ClaimID, "a node declares no id", "Give every node a stable id so edges can reference it.")
			continue
		}
		if seen[id] {
			add("DIAGRAM_DUPLICATE_NODE", id, node.ClaimID, fmt.Sprintf("node id %q is declared twice", id),
				"Use one node per id; the layout cannot place two boxes at one point.")
		}
		seen[id] = true
		if hasDigit(node.Label) && strings.TrimSpace(node.ClaimID) == "" {
			add("UNBOUND_PLOT_FACT", id, "", fmt.Sprintf("node %q states a number with no claimId", node.Label),
				"Bind the node to the reviewed claim that carries the number.")
		}
	}
	groupIDs := map[string]bool{}
	for _, group := range diagram.Groups {
		if strings.TrimSpace(group.ID) == "" {
			add("DIAGRAM_GROUP_ID_MISSING", "", "", "a group declares no id", "Give every group a stable id.")
			continue
		}
		groupIDs[group.ID] = true
	}
	for _, node := range diagram.Nodes {
		if node.Group != "" && !groupIDs[node.Group] {
			add("DIAGRAM_UNKNOWN_GROUP", node.ID, node.ClaimID, fmt.Sprintf("node %q references undeclared group %q", node.ID, node.Group),
				"Declare the group so the band and its label can be drawn.")
		}
	}
	for _, edge := range diagram.Edges {
		if !seen[strings.TrimSpace(edge.From)] {
			add("DIAGRAM_UNKNOWN_NODE", edge.ID, edge.ClaimID, fmt.Sprintf("edge %q starts at unknown node %q", edge.ID, edge.From),
				"Reference a declared node id.")
		}
		if !seen[strings.TrimSpace(edge.To)] {
			add("DIAGRAM_UNKNOWN_NODE", edge.ID, edge.ClaimID, fmt.Sprintf("edge %q ends at unknown node %q", edge.ID, edge.To),
				"Reference a declared node id.")
		}
		switch strings.ToLower(strings.TrimSpace(edge.Kind)) {
		case EdgeSequence, EdgeCausal, EdgeFeedback, EdgeComposition, EdgeContrast, EdgeBeforeAfter, EdgeFlow:
		case "":
			add("DIAGRAM_EDGE_KIND_MISSING", edge.ID, edge.ClaimID, fmt.Sprintf("edge %q declares no kind", edge.ID),
				"Declare sequence, causal, feedback, composition, contrast, before_after, or flow.")
		default:
			add("DIAGRAM_EDGE_KIND_UNKNOWN", edge.ID, edge.ClaimID, fmt.Sprintf("edge kind %q is not in the relation vocabulary", edge.Kind),
				"Declare sequence, causal, feedback, composition, contrast, before_after, or flow.")
		}
		if hasDigit(edge.Label) && strings.TrimSpace(edge.ClaimID) == "" {
			add("UNBOUND_PLOT_FACT", edge.ID, "", fmt.Sprintf("edge %q states a number with no claimId", edge.Label),
				"Bind the edge label to the reviewed claim.")
		}
	}
	return Diagnostics{Issues: issues}
}

// checkFlowConservation verifies that declared flow quantities balance at every
// node with a declared total. It runs whenever the graph declares a flow edge.
func checkFlowConservation(diagram Diagram) []Issue {
	issues := make([]Issue, 0)
	hasFlow := false
	for _, edge := range diagram.Edges {
		if strings.EqualFold(edge.Kind, EdgeFlow) && edge.Value != nil {
			hasFlow = true
		}
	}
	if !hasFlow {
		return issues
	}
	inflow := map[string]float64{}
	outflow := map[string]float64{}
	for _, edge := range diagram.Edges {
		if !strings.EqualFold(edge.Kind, EdgeFlow) || edge.Value == nil {
			continue
		}
		outflow[edge.From] += *edge.Value
		inflow[edge.To] += *edge.Value
	}
	nodes := make([]DNode, 0, len(diagram.Nodes))
	nodes = append(nodes, diagram.Nodes...)
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })
	for _, node := range nodes {
		declared := 0.0
		if node.Value != nil {
			declared = *node.Value
		}
		balance := inflow[node.ID] - outflow[node.ID]
		if math.Abs(balance-declared) <= 1e-6+math.Abs(declared)*1e-6 {
			continue
		}
		issues = append(issues, Issue{
			Code: "FLOW_NOT_CONSERVED", Figure: diagram.ID, Mark: node.ID, ClaimID: node.ClaimID,
			Detail: fmt.Sprintf("node %q receives %s and sends %s, leaving %s unaccounted against its declared %s",
				node.ID, formatNumber(inflow[node.ID]), formatNumber(outflow[node.ID]), formatNumber(balance), formatNumber(declared)),
			Hint: "Declare every flow quantity, including the one the source leaves out, or drop the total so no reader sees an unbalanced flow.",
		})
	}
	return issues
}

// ---------------------------------------------------------------------------
// Layered layout
// ---------------------------------------------------------------------------

type diagramLayout struct {
	nodes     map[string]DNode
	layerOf   map[string]int
	order     [][]string
	boxes     map[string]plotRect
	feedback  map[string]bool
	backEdge  map[string]bool
	layerGap  []float64
	width     float64
	height    float64
	bands     []diagramBand
	lanes     map[string]float64
	nodeLines map[string][]string
	direction string
}

type diagramBand struct {
	groupID string
	label   string
	rect    plotRect
}

const (
	dgFontNode  = 13.0
	dgFontEdge  = 12.5
	dgFontGroup = 12.5
	dgPadX      = 10.0
	dgPadY      = 8.0
	dgNodeGap   = 10.0
	dgLayerGap  = 40.0
	dgMargin    = 6.0
)

func planDiagram(diagram Diagram, labels Labels, direction string) *diagramLayout {
	layout := &diagramLayout{
		nodes:     map[string]DNode{},
		layerOf:   map[string]int{},
		boxes:     map[string]plotRect{},
		feedback:  map[string]bool{},
		backEdge:  map[string]bool{},
		lanes:     map[string]float64{},
		nodeLines: map[string][]string{},
		direction: direction,
	}
	for _, node := range diagram.Nodes {
		layout.nodes[node.ID] = node
	}
	edges := diagram.Edges
	// DFS cycle detection over the declared order: every back edge is preserved
	// and moved to the feedback lane instead of being dropped.
	state := map[string]int{}
	adjacency := map[string][]DEdge{}
	for _, edge := range edges {
		adjacency[edge.From] = append(adjacency[edge.From], edge)
	}
	var visit func(string)
	visit = func(id string) {
		state[id] = 1
		for _, edge := range adjacency[id] {
			switch state[edge.To] {
			case 1:
				layout.backEdge[edge.ID] = true
				layout.feedback[edge.ID] = true
			case 0:
				visit(edge.To)
			}
		}
		state[id] = 2
	}
	ids := make([]string, 0, len(diagram.Nodes))
	for _, node := range diagram.Nodes {
		ids = append(ids, node.ID)
	}
	for _, id := range ids {
		if state[id] == 0 {
			visit(id)
		}
	}
	for _, edge := range edges {
		if strings.EqualFold(edge.Kind, EdgeFeedback) {
			layout.feedback[edge.ID] = true
			layout.backEdge[edge.ID] = true
		}
	}
	// Longest-path layering over the acyclic remainder.
	indegree := map[string]int{}
	for _, id := range ids {
		indegree[id] = 0
	}
	forward := map[string][]DEdge{}
	for _, edge := range edges {
		if layout.backEdge[edge.ID] {
			continue
		}
		forward[edge.From] = append(forward[edge.From], edge)
		indegree[edge.To]++
	}
	queue := make([]string, 0, len(ids))
	for _, id := range ids {
		if indegree[id] == 0 {
			queue = append(queue, id)
		}
	}
	sort.SliceStable(queue, func(i, j int) bool { return declarationIndex(ids, queue[i]) < declarationIndex(ids, queue[j]) })
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, edge := range forward[id] {
			if layout.layerOf[edge.To] < layout.layerOf[id]+1 {
				layout.layerOf[edge.To] = layout.layerOf[id] + 1
			}
			indegree[edge.To]--
			if indegree[edge.To] == 0 {
				queue = append(queue, edge.To)
			}
		}
	}
	maxLayer := 0
	for _, id := range ids {
		if layout.layerOf[id] > maxLayer {
			maxLayer = layout.layerOf[id]
		}
	}
	layout.order = make([][]string, maxLayer+1)
	for _, id := range ids {
		layer := layout.layerOf[id]
		layout.order[layer] = append(layout.order[layer], id)
	}
	// Two deterministic barycenter sweeps reduce crossings without ever
	// reordering equal scores.
	for sweep := 0; sweep < 2; sweep++ {
		for layer := 1; layer < len(layout.order); layer++ {
			scores := map[string]float64{}
			for _, id := range layout.order[layer] {
				total, count := 0.0, 0
				for _, edge := range edges {
					if layout.backEdge[edge.ID] {
						continue
					}
					if edge.To == id {
						total += float64(indexOf(layout.order[layer-1], edge.From))
						count++
					}
				}
				if count > 0 {
					scores[id] = total / float64(count)
				} else {
					scores[id] = float64(indexOf(layout.order[layer], id))
				}
			}
			sort.SliceStable(layout.order[layer], func(i, j int) bool {
				return scores[layout.order[layer][i]] < scores[layout.order[layer][j]]
			})
		}
	}
	// Node sizes from Go-measured wrapped labels.
	sizes := map[string][2]float64{}
	maxWrap := 132.0
	if direction == "down" {
		maxWrap = 168
	}
	for _, node := range diagram.Nodes {
		lines := WrapBlocks(firstNonEmpty(node.Label, node.ID), maxWrap, dgFontNode, 3)
		layout.nodeLines[node.ID] = lines
		width := 0.0
		for _, line := range lines {
			if measured := WidthPX(line, dgFontNode); measured > width {
				width = measured
			}
		}
		width = math.Max(72, width+dgPadX*2)
		height := math.Max(38, float64(len(lines))*LineHeight(dgFontNode)+dgPadY*2)
		sizes[node.ID] = [2]float64{width, height}
	}
	// Layer gaps must fit the widest edge label so no label is ever cut off.
	layout.layerGap = make([]float64, maxLayer)
	for index := range layout.layerGap {
		layout.layerGap[index] = dgLayerGap
	}
	for _, edge := range edges {
		if layout.backEdge[edge.ID] || strings.TrimSpace(edge.Label) == "" {
			continue
		}
		from, to := layout.layerOf[edge.From], layout.layerOf[edge.To]
		if from == to {
			continue
		}
		lines := WrapBlocks(edge.Label, 118, dgFontEdge, 2)
		width := 0.0
		for _, line := range lines {
			if measured := WidthPX(line, dgFontEdge); measured > width {
				width = measured
			}
		}
		low := minInt(from, to)
		if low < len(layout.layerGap) && width+18 > layout.layerGap[low] {
			layout.layerGap[low] = width + 18
		}
	}
	// Place boxes.
	layerExtent := make([]float64, len(layout.order))
	crossExtent := make([]float64, len(layout.order))
	for layer, ids := range layout.order {
		for _, id := range ids {
			size := sizes[id]
			if direction == "right" {
				layerExtent[layer] = math.Max(layerExtent[layer], size[0])
			} else {
				layerExtent[layer] = math.Max(layerExtent[layer], size[1])
			}
		}
		total := 0.0
		for _, id := range ids {
			size := sizes[id]
			cross := size[1]
			if direction == "down" {
				cross = size[0]
			}
			total += cross
		}
		total += dgNodeGap * float64(maxInt(0, len(ids)-1))
		crossExtent[layer] = total
	}
	maxCross := 0.0
	for _, extent := range crossExtent {
		if extent > maxCross {
			maxCross = extent
		}
	}
	flowPos := dgMargin
	if direction == "down" {
		flowPos = dgMargin + 14 // room for a group band label
	}
	for layer, ids := range layout.order {
		cross := dgMargin + (maxCross-crossExtent[layer])/2
		if direction == "down" {
			cross = dgMargin
		}
		for _, id := range ids {
			size := sizes[id]
			if direction == "right" {
				width := layerExtent[layer]
				x := flowPos + (width-size[0])/2
				layout.boxes[id] = plotRect{x1: x, y1: cross, x2: x + size[0], y2: cross + size[1]}
				cross += size[1] + dgNodeGap
				continue
			}
			height := layerExtent[layer]
			y := flowPos + (height-size[1])/2
			layout.boxes[id] = plotRect{x1: cross, y1: y, x2: cross + size[0], y2: y + size[1]}
			cross += size[0] + dgNodeGap
		}
		if direction == "right" {
			flowPos += layerExtent[layer] + layout.gapAfter(layer)
		} else {
			flowPos += layerExtent[layer] + layout.gapAfter(layer)
		}
	}
	contentFlow := flowPos
	if direction == "right" {
		layout.width = contentFlow
		layout.height = dgMargin*2 + maxCross
	} else {
		layout.height = contentFlow + 8
		layout.width = dgMargin*2 + maxCross
	}
	// Group bands need room above the topmost row for their label, so the whole
	// graph shifts down once when any group is declared.
	if len(diagram.Groups) > 0 {
		for id, box := range layout.boxes {
			box.y1 += 18
			box.y2 += 18
			layout.boxes[id] = box
		}
		layout.height += 18
	}
	// Group bands.
	groupOrder := make([]DGroup, 0, len(diagram.Groups))
	groupOrder = append(groupOrder, diagram.Groups...)
	for _, group := range groupOrder {
		var box plotRect
		found := false
		for _, node := range diagram.Nodes {
			if node.Group != group.ID {
				continue
			}
			rect := layout.boxes[node.ID]
			if !found {
				box = rect
				found = true
				continue
			}
			box.x1 = math.Min(box.x1, rect.x1)
			box.y1 = math.Min(box.y1, rect.y1)
			box.x2 = math.Max(box.x2, rect.x2)
			box.y2 = math.Max(box.y2, rect.y2)
		}
		if !found {
			continue
		}
		if direction == "right" {
			box.x1 -= 5
			box.x2 += 5
			box.y1 -= 16
			box.y2 += 5
		} else {
			box.y1 -= 16
			box.y2 += 5
			box.x1 -= 5
			box.x2 += 5
		}
		layout.bands = append(layout.bands, diagramBand{groupID: group.ID, label: group.Label, rect: box})
	}
	// Feedback lane on the outer side, one lane per feedback edge.
	laneBase := layout.width + 22
	laneOffset := 0.0
	for index, edge := range edges {
		if !layout.feedback[edge.ID] {
			continue
		}
		lane := laneBase + laneOffset
		layout.lanes[edge.ID] = lane
		laneOffset += 12
		_ = index
	}
	if laneOffset > 0 {
		layout.width += laneOffset + 28
	}
	// The feedback lane label needs room in the cross axis too.
	if laneOffset > 0 {
		layout.height += 4
	}
	return layout
}

func (l *diagramLayout) gapAfter(layer int) float64 {
	if layer < len(l.layerGap) {
		return l.layerGap[layer]
	}
	return dgLayerGap
}

func declarationIndex(ids []string, id string) int { return indexOf(ids, id) }

func indexOf(values []string, value string) int {
	for index, candidate := range values {
		if candidate == value {
			return index
		}
	}
	return -1
}

// ---------------------------------------------------------------------------
// SVG rendering
// ---------------------------------------------------------------------------

func renderDiagram(diagram Diagram, layout *diagramLayout, labels Labels, direction string, strategy Strategy, minViewport float64, variant string) (string, error) {
	markerID := "dr-arrow-" + diagram.ID
	if variant != "" {
		markerID += "-" + variant
	}
	var out strings.Builder
	width := math.Max(layout.width, 220)
	height := math.Max(layout.height, 120)
	out.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ` + number(width) + ` ` + number(height) + `" role="img" data-dr-figure="` + html.EscapeString(diagram.ID) + `" data-dr-strategy="` + string(strategy) + `"`)
	if minViewport > 0 {
		out.WriteString(` data-dr-min-viewport="` + number(minViewport) + `"`)
	}
	out.WriteString(` aria-label="` + html.EscapeString(firstNonEmpty(diagram.Title, diagram.ID)) + `">`)
	out.WriteString(`<defs><marker id="` + html.EscapeString(markerID) + `" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto"><path d="M 0 0 L 10 5 L 0 10 z" fill="` + colorMuted + `"/></marker></defs>`)
	// Group bands behind everything.
	for _, band := range layout.bands {
		out.WriteString(`<rect class="dr-fig-group" x="` + number(band.rect.x1) + `" y="` + number(band.rect.y1) + `" width="` + number(band.rect.x2-band.rect.x1) + `" height="` + number(band.rect.y2-band.rect.y1) + `" rx="6" fill="` + colorGrid + `" fill-opacity="0.5"/>`)
		if label := strings.TrimSpace(band.label); label != "" {
			lines := WrapBlocks(label, math.Max(60, band.rect.x2-band.rect.x1-6), dgFontGroup, 1)
			if len(lines) > 0 {
				out.WriteString(`<text x="` + number(band.rect.x1+2) + `" y="` + number(band.rect.y1+dgFontGroup) + `" font-size="` + number(dgFontGroup) + `" fill="` + colorMuted + `" data-mark="group">` + html.EscapeString(lines[0]) + `</text>`)
			}
		}
	}
	// Edges first so node boxes sit on top.
	for _, edge := range diagram.Edges {
		from, okFrom := layout.boxes[edge.From]
		to, okTo := layout.boxes[edge.To]
		if !okFrom || !okTo {
			continue
		}
		if feedback, ok := layout.lanes[edge.ID]; ok {
			renderFeedbackEdge(&out, diagram, edge, from, to, feedback, labels, width, markerID)
			continue
		}
		renderForwardEdge(&out, diagram, edge, from, to, direction, markerID)
	}
	// Nodes.
	for _, node := range diagram.Nodes {
		box, ok := layout.boxes[node.ID]
		if !ok {
			continue
		}
		out.WriteString(`<rect class="dr-fig-node" data-mark="` + html.EscapeString(node.ID) + `" data-claim="` + html.EscapeString(node.ClaimID) + `" x="` + number(box.x1) + `" y="` + number(box.y1) + `" width="` + number(box.x2-box.x1) + `" height="` + number(box.y2-box.y1) + `" rx="5" fill="` + colorPaperHex + `" stroke="` + colorMuted + `" stroke-width="1.2"/>`)
		lines := layout.nodeLines[node.ID]
		if len(lines) == 0 {
			lines = WrapBlocks(firstNonEmpty(node.Label, node.ID), math.Max(40, box.x2-box.x1-dgPadX*2), dgFontNode, 3)
		}
		lineHeight := LineHeight(dgFontNode)
		startY := box.y1 + (box.y2-box.y1-float64(len(lines))*lineHeight)/2
		for index, line := range lines {
			out.WriteString(`<text x="` + number((box.x1+box.x2)/2) + `" y="` + number(startY+lineHeight*float64(index)+dgFontNode*0.92) + `" text-anchor="middle" font-size="` + number(dgFontNode) + `" fill="` + colorInk + `" data-mark="` + html.EscapeString(node.ID) + `" data-claim="` + html.EscapeString(node.ClaimID) + `">` + html.EscapeString(line) + `</text>`)
		}
	}
	out.WriteString(`</svg>`)
	return out.String(), nil
}

func renderForwardEdge(out *strings.Builder, diagram Diagram, edge DEdge, from, to plotRect, direction, markerID string) {
	var x1, y1, x2, y2, midX, midY float64
	if direction == "down" {
		x1, y1 = (from.x1+from.x2)/2, from.y2
		x2, y2 = (to.x1+to.x2)/2, to.y1
		midY = (y1 + y2) / 2
		out.WriteString(`<path class="dr-fig-edge" data-mark="` + html.EscapeString(firstNonEmpty(edge.ID, edge.From+"->"+edge.To)) + `" data-claim="` + html.EscapeString(edge.ClaimID) + `" d="M ` + number(x1) + ` ` + number(y1) + ` L ` + number(x1) + ` ` + number(midY) + ` L ` + number(x2) + ` ` + number(midY) + ` L ` + number(x2) + ` ` + number(y2) + `" fill="none" stroke="` + colorMuted + `" stroke-width="1.3" marker-end="url(#` + html.EscapeString(markerID) + `)"/>`)
		if label := strings.TrimSpace(edge.Label); label != "" {
			lines := WrapBlocks(label, 118, dgFontEdge, 2)
			placeEdgeLabel(out, lines, x2, midY-4, edge.ClaimID)
		}
		return
	}
	x1, y1 = from.x2, (from.y1+from.y2)/2
	x2, y2 = to.x1, (to.y1+to.y2)/2
	midX = (x1 + x2) / 2
	out.WriteString(`<path class="dr-fig-edge" data-mark="` + html.EscapeString(firstNonEmpty(edge.ID, edge.From+"->"+edge.To)) + `" data-claim="` + html.EscapeString(edge.ClaimID) + `" d="M ` + number(x1) + ` ` + number(y1) + ` L ` + number(midX) + ` ` + number(y1) + ` L ` + number(midX) + ` ` + number(y2) + ` L ` + number(x2) + ` ` + number(y2) + `" fill="none" stroke="` + colorMuted + `" stroke-width="1.3" marker-end="url(#` + html.EscapeString(markerID) + `)"/>`)
	if label := strings.TrimSpace(edge.Label); label != "" {
		lines := WrapBlocks(label, 118, dgFontEdge, 2)
		placeEdgeLabel(out, lines, midX, (y1+y2)/2-4, edge.ClaimID)
	}
}

func placeEdgeLabel(out *strings.Builder, lines []string, x, y float64, claim string) {
	width := 0.0
	for _, line := range lines {
		if measured := WidthPX(line, dgFontEdge); measured > width {
			width = measured
		}
	}
	height := float64(len(lines)) * LineHeight(dgFontEdge)
	top := y - height/2
	out.WriteString(`<rect x="` + number(x-width/2-2) + `" y="` + number(top) + `" width="` + number(width+4) + `" height="` + number(height) + `" fill="` + colorPaperHex + `" fill-opacity="0.92"/>`)
	for index, line := range lines {
		out.WriteString(`<text x="` + number(x) + `" y="` + number(top+LineHeight(dgFontEdge)*float64(index)+dgFontEdge*0.92) + `" text-anchor="middle" font-size="` + number(dgFontEdge) + `" fill="` + colorMuted + `" data-mark="edge-label" data-claim="` + html.EscapeString(claim) + `">` + html.EscapeString(line) + `</text>`)
	}
}

func renderFeedbackEdge(out *strings.Builder, diagram Diagram, edge DEdge, from, to plotRect, lane float64, labels Labels, svgWidth float64, markerID string) {
	label := firstNonEmpty(edge.Label, labels.Feedback)
	startX, startY := from.x2, (from.y1+from.y2)/2
	endX, endY := to.x2, (to.y1+to.y2)/2
	// The feedback lane routes on the outer side: source → lane → target, always
	// keeping the arrowhead and the label so a cycle is legible, never deleted.
	out.WriteString(`<path class="dr-fig-edge dr-fig-feedback" data-mark="` + html.EscapeString(firstNonEmpty(edge.ID, edge.From+"->"+edge.To)) + `" data-claim="` + html.EscapeString(edge.ClaimID) + `" d="M ` + number(startX) + ` ` + number(startY) + ` L ` + number(lane) + ` ` + number(startY) + ` L ` + number(lane) + ` ` + number(endY) + ` L ` + number(endX) + ` ` + number(endY) + `" fill="none" stroke="` + colorMuted + `" stroke-width="1.3" stroke-dasharray="5 3" marker-end="url(#` + html.EscapeString(markerID) + `)"/>`)
	lines := WrapBlocks(label, 96, dgFontEdge, 2)
	midY := (startY + endY) / 2
	labelX := lane
	labelWidth := 0.0
	for _, line := range lines {
		if measured := WidthPX(line, dgFontEdge); measured > labelWidth {
			labelWidth = measured
		}
	}
	if labelX+labelWidth/2 > svgWidth-2 {
		labelX = math.Max(labelWidth/2+2, svgWidth-2-labelWidth/2)
	}
	placeEdgeLabel(out, lines, labelX, math.Max(midY, dgFontEdge), edge.ClaimID)
}

func diagramTable(diagram Diagram, labels Labels, layout *diagramLayout) TableSpec {
	table := TableSpec{ID: diagram.ID + "-table", Title: diagram.Title, Note: diagram.Note, Source: diagram.Source}
	table.Columns = []ColumnSpec{
		{Label: labels.From, Kind: "node"},
		{Label: labels.EdgeLabel, Kind: "edge"},
		{Label: labels.To, Kind: "node"},
	}
	for _, edge := range diagram.Edges {
		label := edge.Label
		kind := strings.ToLower(strings.TrimSpace(edge.Kind))
		if localized, ok := labels.EdgeKinds[kind]; ok && strings.TrimSpace(localized) != "" {
			kind = localized
		}
		if label == "" {
			label = labels.EdgeLabel + ": " + kind
		} else if kind != "" {
			label = label + " · " + kind
		}
		if layout.feedback[edge.ID] {
			label = label + " · " + labels.Feedback
		}
		if edge.Value != nil {
			label = label + " · " + formatNumber(*edge.Value)
		}
		from := firstNonEmpty(layout.nodes[edge.From].Label, edge.From)
		to := firstNonEmpty(layout.nodes[edge.To].Label, edge.To)
		table.Rows = append(table.Rows, TableRow{Cells: []string{from, label, to}, ClaimID: edge.ClaimID})
	}
	return table
}
