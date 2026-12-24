//go:build !windows

package main

// Non-Windows servers retain the existing console-only startup.
func openDefaultBrowser(string) error { return nil }
