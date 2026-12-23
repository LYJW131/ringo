//go:build !windows

package app

func restrictPrivateFileACL(string) error { return nil }
