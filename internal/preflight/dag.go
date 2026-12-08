package preflight

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The dry run writes the pipeline's graph in DOT: processes are nodes
// labelled with their names, operators nodes with an xlabel such as "filter",
// and channels the edges between them:
//
//	v137 [shape=circle,label="",fixedsize=true,width=0.1,xlabel="filter"];
//	v219 [label="NFCORE_RNASEQ:RNASEQ:...:TRIMGALORE"];
//	v137 -> v219 [label="ch_reads"];
var (
	dotNode  = regexp.MustCompile(`^\s*(\w+) \[(.*)\];\s*$`)
	dotEdge  = regexp.MustCompile(`^\s*(\w+) -> (\w+)`)
	dotLabel = regexp.MustCompile(`(?:^|,)(x?label)="((?:[^"\\]|\\.)*)"`)
)

// graph is the dry run's DAG: the name of each node (a process's name, or
// an operator's), and the nodes feeding each node.
type graph struct {
	name     map[string]string
	upstream map[string][]string
}

func parseDOT(dot string) graph {
	g := graph{name: map[string]string{}, upstream: map[string][]string{}}
	for line := range strings.SplitSeq(dot, "\n") {
		if m := dotEdge.FindStringSubmatch(line); m != nil {
			if !slices.Contains(g.upstream[m[2]], m[1]) {
				g.upstream[m[2]] = append(g.upstream[m[2]], m[1])
			}
			continue
		}
		m := dotNode.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		label, xlabel := "", ""
		for _, l := range dotLabel.FindAllStringSubmatch(m[2], -1) {
			if l[1] == "label" {
				label = l[2]
			} else {
				xlabel = l[2]
			}
		}
		g.name[m[1]] = cmp.Or(label, xlabel)
	}
	return g
}

// Operators that can let fewer items through than they receive.
var dropping = map[string]bool{
	"filter": true, "branch": true, "join": true, "combine": true, "cross": true,
	"first": true, "take": true, "until": true, "unique": true, "distinct": true,
}

// feeders are the processes nearest upstream of a node, and the operators
// that can drop items on the way to it.
func (g graph) feeders(node string, processes map[string]bool) (feeding, ops []string) {
	seen := map[string]bool{node: true}
	queue := slices.Clone(g.upstream[node])
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		if seen[n] {
			continue
		}
		seen[n] = true
		if name := g.name[n]; processes[name] {
			feeding = append(feeding, name)
			continue
		} else if dropping[name] && !slices.Contains(ops, name) {
			ops = append(ops, name)
		}
		queue = append(queue, g.upstream[n]...)
	}
	slices.Sort(feeding)
	slices.Sort(ops)
	return slices.Compact(feeding), ops
}

// whereItStopped explains the processes that created no task in the dry run:
// those whose feeding processes all ran are where the run stopped, as their
// input was dropped on the way. The rest only wait on those.
func whereItStopped(dot string, reached, noStub, unreached []string) []string {
	if dot == "" || len(unreached) == 0 {
		return nil
	}
	g := parseDOT(dot)
	processes := map[string]bool{}
	for _, list := range [][]string{reached, noStub, unreached} {
		for _, p := range list {
			processes[p] = true
		}
	}
	nodes := map[string]string{} // process name -> node
	for id, name := range g.name {
		if processes[name] && (nodes[name] == "" || id < nodes[name]) {
			nodes[name] = id
		}
	}
	var lines []string
	for _, p := range unreached {
		node, found := nodes[p]
		if !found {
			continue
		}
		feeding, ops := g.feeders(node, processes)
		if len(feeding) == 0 || slices.ContainsFunc(feeding, func(f string) bool { return slices.Contains(unreached, f) }) {
			continue // fed by nothing that runs, or waiting on another process that did not run
		}
		var stubless []string
		for _, f := range feeding {
			if slices.Contains(noStub, f) {
				stubless = append(stubless, simpleName(f))
			}
		}
		short := make([]string, len(feeding))
		for i, f := range feeding {
			short[i] = simpleName(f)
		}
		switch {
		case len(stubless) > 0:
			lines = append(lines, fmt.Sprintf("%s was not reached: it needs files from %s, which has no stub and so created none",
				simpleName(p), strings.Join(stubless, ", ")))
		case len(ops) > 0:
			lines = append(lines, fmt.Sprintf("the dry run stopped before %s: what feeds it ran (%s), but nothing came through %s. "+
				"Stub outputs are empty files, and a pipeline that checks their content, such as a read count, drops them there",
				simpleName(p), strings.Join(short, ", "), orList(ops)))
		default:
			lines = append(lines, fmt.Sprintf("the dry run stopped before %s: what feeds it ran (%s), but sent it nothing",
				simpleName(p), strings.Join(short, ", ")))
		}
	}
	slices.Sort(lines)
	return slices.Compact(lines)
}

func orList(items []string) string {
	if len(items) == 1 {
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " or " + items[len(items)-1]
}
