package main

import "testing"

func TestParseMonitorLine(t *testing.T) {
	t.Run("standard quoted line", func(t *testing.T) {
		line := `1700000000.123456 [0 127.0.0.1:54321] "SET" "foo" "bar"`
		e, ok := parseMonitorLine(line)
		if !ok {
			t.Fatal("expected ok=true")
		}
		if e.Command != "SET" {
			t.Errorf("Command = %q, want SET", e.Command)
		}
		if len(e.Args) != 2 || e.Args[0] != "foo" || e.Args[1] != "bar" {
			t.Errorf("Args = %v, want [foo bar]", e.Args)
		}
		if e.Db != "0" {
			t.Errorf("Db = %q, want 0", e.Db)
		}
		if e.Client != "127.0.0.1:54321" {
			t.Errorf("Client = %q, want 127.0.0.1:54321", e.Client)
		}
		if e.Raw != line {
			t.Errorf("Raw = %q, want original line", e.Raw)
		}
	})

	t.Run("lowercase command upper-cased", func(t *testing.T) {
		line := `1700000000.2 [1 10.0.0.5:6379] "get" "k"`
		e, ok := parseMonitorLine(line)
		if !ok {
			t.Fatal("expected ok=true")
		}
		if e.Command != "GET" {
			t.Errorf("Command = %q, want GET", e.Command)
		}
		if e.Db != "1" {
			t.Errorf("Db = %q, want 1", e.Db)
		}
		if e.Client != "10.0.0.5:6379" {
			t.Errorf("Client = %q, want 10.0.0.5:6379", e.Client)
		}
	})

	t.Run("handshake OK skipped", func(t *testing.T) {
		if _, ok := parseMonitorLine("OK"); ok {
			t.Error("handshake OK should be skipped")
		}
	})

	t.Run("blank line skipped", func(t *testing.T) {
		if _, ok := parseMonitorLine("   "); ok {
			t.Error("blank line should be skipped")
		}
	})

	t.Run("no quotes falls back to fields", func(t *testing.T) {
		line := `GET k`
		e, ok := parseMonitorLine(line)
		if !ok {
			t.Fatal("expected ok=true")
		}
		if e.Command != "GET" {
			t.Errorf("Command = %q, want GET", e.Command)
		}
		if len(e.Args) != 1 || e.Args[0] != "k" {
			t.Errorf("Args = %v, want [k]", e.Args)
		}
	})
}
