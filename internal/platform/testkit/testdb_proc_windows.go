//go:build windows

package testkit

func processAlive(int) bool { return true }

func watch(string) {}
