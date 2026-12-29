// Package ime abstracts input-method get/set across platforms.
package ime

import (
	"context"
	"errors"
)

// ErrSourceNotFound is returned when a requested input-source ID
// is not installed or not enabled on this machine.
var ErrSourceNotFound = errors.New("ime: input source not found")

// Source is one selectable input source (keyboard layout or input mode).
// Type and Languages are platform metadata; both may be empty on platforms
// that do not report them (Windows).
type Source struct {
	ID        string   `json:"id"`
	Name      string   `json:"name,omitempty"`
	Type      string   `json:"type,omitempty"`
	Languages []string `json:"languages,omitempty"`
}

// Backend is the platform-specific switcher interface. Future backends
// (Windows Imm32, Linux ibus/fcitx) implement the same two methods.
type Backend interface {
	Name() string
	GetActive(ctx context.Context) (string, error)
	SetActive(ctx context.Context, id string) error
	ListEnabled(ctx context.Context) ([]Source, error)
}
