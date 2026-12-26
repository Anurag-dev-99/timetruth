//go:build !windows

package main

import "context"

func AcquireSingleInstance() (func(), bool) {
	return func() {}, true
}

func IsAutoStartEnabled() bool {
	return false
}

func SetAutoStart(_ bool) error {
	return nil
}

func RunDesktopUI(ctx context.Context, _ *ConfigManager, _ *TrackerCoordinator, _ string, _ func()) {
	<-ctx.Done()
}
