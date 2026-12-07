package data

// DemoEventNames exposes the sample event names to the external tests.
func DemoEventNames() []string {
	names := make([]string, len(demoEvents))
	for i, d := range demoEvents {
		names[i] = d.name
	}
	return names
}
