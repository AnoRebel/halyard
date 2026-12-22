//go:build !linux && !windows

package scheme

func register(string) error { return nil }
