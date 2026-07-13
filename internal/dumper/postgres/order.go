package postgres

import "sort"

// topoSort orders entities so that every dependency appears before the
// entities that depend on it (Kahn's algorithm), breaking ties
// alphabetically (by key) for deterministic output. Any entities involved
// in a dependency cycle are appended at the end, alphabetically, and
// returned separately so the caller can warn about them.
func topoSort(entities []*entity) (ordered []*entity, cyclic []string) {
	byKey := make(map[string]*entity, len(entities))
	inDegree := make(map[string]int, len(entities))
	dependents := make(map[string][]string, len(entities))

	for _, e := range entities {
		byKey[e.key()] = e
		if _, ok := inDegree[e.key()]; !ok {
			inDegree[e.key()] = 0
		}
	}

	for _, e := range entities {
		for dep := range e.dependsOn {
			if _, ok := byKey[dep]; !ok {
				continue // dependency not present in this dump (external/system relation)
			}
			inDegree[e.key()]++
			dependents[dep] = append(dependents[dep], e.key())
		}
	}

	var ready []string
	for key, deg := range inDegree {
		if deg == 0 {
			ready = append(ready, key)
		}
	}
	sort.Strings(ready)

	visited := make(map[string]bool, len(entities))
	for len(ready) > 0 {
		sort.Strings(ready)
		key := ready[0]
		ready = ready[1:]
		visited[key] = true
		ordered = append(ordered, byKey[key])

		next := dependents[key]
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
			if !visited[e.key()] {
				remaining = append(remaining, e.key())
			}
		}
		sort.Strings(remaining)
		for _, key := range remaining {
			ordered = append(ordered, byKey[key])
		}
		cyclic = remaining
	}

	return ordered, cyclic
}
