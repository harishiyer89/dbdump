package clickhouse

import "sort"

// topoSort orders entities so that every dependency appears before the
// entities that depend on it (Kahn's algorithm), breaking ties
// alphabetically for deterministic output. Any entities involved in a
// dependency cycle are appended at the end, alphabetically, and returned
// separately so the caller can warn about them.
func topoSort(entities []*entity) (ordered []*entity, cyclic []string) {
	byName := make(map[string]*entity, len(entities))
	inDegree := make(map[string]int, len(entities))
	dependents := make(map[string][]string, len(entities))

	for _, e := range entities {
		byName[e.Name] = e
		if _, ok := inDegree[e.Name]; !ok {
			inDegree[e.Name] = 0
		}
	}

	for _, e := range entities {
		for dep := range e.dependsOn {
			if _, ok := byName[dep]; !ok {
				continue // dependency not present in this dump (external/system table)
			}
			inDegree[e.Name]++
			dependents[dep] = append(dependents[dep], e.Name)
		}
	}

	var ready []string
	for name, deg := range inDegree {
		if deg == 0 {
			ready = append(ready, name)
		}
	}
	sort.Strings(ready)

	visited := make(map[string]bool, len(entities))
	for len(ready) > 0 {
		sort.Strings(ready)
		name := ready[0]
		ready = ready[1:]
		visited[name] = true
		ordered = append(ordered, byName[name])

		next := dependents[name]
		sort.Strings(next)
		for _, dep := range next {
			inDegree[dep]--
			if inDegree[dep] == 0 {
				ready = append(ready, dep)
			}
		}
	}

	if len(ordered) < len(entities) {
		var remaining []string
		for _, e := range entities {
			if !visited[e.Name] {
				remaining = append(remaining, e.Name)
			}
		}
		sort.Strings(remaining)
		for _, name := range remaining {
			ordered = append(ordered, byName[name])
		}
		cyclic = remaining
	}

	return ordered, cyclic
}
