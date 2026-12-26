//go:build !windows

package main

// ForegroundSample captures the active foreground window and idle time.
type ForegroundSample struct {
	ProcessPath string
	WindowTitle string
	IdleMS      uint64
}

// SampleForegroundWindow is a non-Windows stub used when running tests or local previews on Linux/macOS.
func SampleForegroundWindow() (ForegroundSample, error) {
	return ForegroundSample{
		ProcessPath: "",
		WindowTitle: "",
		IdleMS:      0,
	}, nil
}

func openBrowserURL(_ string) {}
