package main

import (
	"fmt"
	"sort"
)

func hasAlternativePrerequisites(plans []patientPlan) bool {
	for _, p := range plans {
		if p.Severity == "high" && len(p.ProcedurePrerequisiteAlternatives) > 0 {
			return true
		}
	}
	return false
}

func cloneAlternativePrerequisites(input map[string][]string) map[string][]string {
	result := map[string][]string{}
	for id, options := range input {
		result[id] = append([]string(nil), options...)
	}
	return result
}

// Counts are prescriptions, not substitutes: the solver may choose which
// prescribed relaxing session supports a target, but cannot invent more.
func prerequisiteChoices(plan patientPlan) map[string][]string {
	choices := map[string][]string{}
	if plan.Severity != "high" {
		return choices
	}
	for target, prep := range plan.ProcedurePrerequisites {
		choices[target] = []string{prep}
	}
	for target, preps := range plan.ProcedurePrerequisiteAlternatives {
		choices[target] = preps
	}
	return choices
}

// Allocate the preparation quota jointly across all linked targets. A max
// flow is needed because multiple targets may share a preparation, while
// another target may have only one allowed choice.
func allocatePrerequisiteCounts(plan patientPlan) (map[string]map[string]int, error) {
	choices := prerequisiteChoices(plan)
	allocation := map[string]map[string]int{}
	targets, preps := []string{}, []string{}
	seen := map[string]bool{}
	demand := 0
	for target, options := range choices {
		if plan.ProcedureCounts[target] <= 0 {
			continue
		}
		targets = append(targets, target)
		demand += plan.ProcedureCounts[target]
		for _, prep := range options {
			if !seen[prep] {
				seen[prep] = true
				preps = append(preps, prep)
			}
		}
	}
	sort.Strings(targets)
	sort.Strings(preps)
	if demand == 0 {
		return allocation, nil
	}
	source, sink := 0, 1+len(targets)+len(preps)
	type edge struct{ to, reverse, capacity int }
	graph := make([][]edge, sink+1)
	add := func(from, to, capacity int) {
		graph[from] = append(graph[from], edge{to, len(graph[to]), capacity})
		graph[to] = append(graph[to], edge{from, len(graph[from]) - 1, 0})
	}
	prepNodes := map[string]int{}
	for i, prep := range preps {
		node := 1 + len(targets) + i
		prepNodes[prep] = node
		add(node, sink, max(0, plan.ProcedureCounts[prep]))
	}
	for i, target := range targets {
		node := i + 1
		add(source, node, plan.ProcedureCounts[target])
		for _, prep := range choices[target] {
			add(node, prepNodes[prep], plan.ProcedureCounts[target])
		}
	}
	flow := 0
	for flow < demand {
		parent, via := make([]int, sink+1), make([]int, sink+1)
		for i := range parent {
			parent[i] = -1
		}
		parent[source] = source
		queue := []int{source}
		for len(queue) > 0 && parent[sink] < 0 {
			from := queue[0]
			queue = queue[1:]
			for i, e := range graph[from] {
				if e.capacity > 0 && parent[e.to] < 0 {
					parent[e.to], via[e.to] = from, i
					queue = append(queue, e.to)
				}
			}
		}
		if parent[sink] < 0 {
			return nil, fmt.Errorf("patient %d: not enough prerequisite sessions assigned across allowed relaxing procedures", plan.PatientNumber)
		}
		amount := demand - flow
		for node := sink; node != source; node = parent[node] {
			amount = min(amount, graph[parent[node]][via[node]].capacity)
		}
		for node := sink; node != source; node = parent[node] {
			from, i := parent[node], via[node]
			reverse := graph[from][i].reverse
			graph[from][i].capacity -= amount
			graph[node][reverse].capacity += amount
		}
		flow += amount
	}
	for i, target := range targets {
		allocation[target] = map[string]int{}
		node := i + 1
		for _, e := range graph[node] {
			if e.to > len(targets) && e.to < sink {
				count := graph[e.to][e.reverse].capacity
				if count > 0 {
					allocation[target][preps[e.to-1-len(targets)]] += count
				}
			}
		}
	}
	return allocation, nil
}
