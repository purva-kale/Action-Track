// Package people contains the people registry and owner resolution.
package people

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Person is one registry entry. Email is optional; owners without one cannot
// be drafted for (FR-9.5).
type Person struct {
	Name    string   `yaml:"name"`
	Email   string   `yaml:"email,omitempty"`
	Aliases []string `yaml:"aliases,omitempty"`
}

// Registry is the local people file (FR-4.2). Errors never include email
// addresses (NFR-1); they identify people by name only.
type Registry struct {
	path   string
	People []Person
}

type fileFormat struct {
	People []Person `yaml:"people"`
}

// LoadRegistry reads and validates the registry at path. A missing file gives
// an empty registry so that Seed can create it; any other problem is an error.
func LoadRegistry(path string) (*Registry, error) {
	r := &Registry{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read registry %s: %w", path, err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var f fileFormat
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse registry %s: %w", path, err)
	}
	r.People = f.People
	if err := r.Validate(); err != nil {
		return nil, fmt.Errorf("invalid registry %s: %w", path, err)
	}
	return r, nil
}

// Validate checks: non-empty unique names, aliases not claimed by two people
// (or equal to another person's name), and email syntax and uniqueness.
func (r *Registry) Validate() error {
	names := map[string]string{}  // folded name -> name
	claims := map[string]string{} // folded alias -> owner name
	emails := map[string]string{} // folded email -> owner name
	for _, p := range r.People {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			return errors.New("person with empty name")
		}
		key := fold(name)
		if prev, ok := names[key]; ok {
			return fmt.Errorf("duplicate name %q (also %q)", name, prev)
		}
		names[key] = name
	}
	for _, p := range r.People {
		for _, a := range p.Aliases {
			a = strings.TrimSpace(a)
			if a == "" {
				return fmt.Errorf("empty alias for %q", p.Name)
			}
			key := fold(a)
			if other, ok := names[key]; ok && fold(other) != fold(p.Name) {
				return fmt.Errorf("alias %q of %q is the name of %q", a, p.Name, other)
			}
			if owner, ok := claims[key]; ok && fold(owner) != fold(p.Name) {
				return fmt.Errorf("alias %q claimed by both %q and %q", a, owner, p.Name)
			}
			claims[key] = p.Name
		}
		if p.Email == "" {
			continue
		}
		addr, err := mail.ParseAddress(p.Email)
		if err != nil || addr.Address != p.Email {
			return fmt.Errorf("invalid email syntax for %q", p.Name)
		}
		key := fold(p.Email)
		if owner, ok := emails[key]; ok {
			return fmt.Errorf("same email used by %q and %q", owner, p.Name)
		}
		emails[key] = p.Name
	}
	return nil
}

// Seed adds attendee names that are not yet in the registry (matching names
// and aliases case-insensitively). It never changes existing entries or
// emails, and returns the names it added.
func (r *Registry) Seed(attendees []string) []string {
	known := map[string]bool{}
	for _, p := range r.People {
		known[fold(p.Name)] = true
		for _, a := range p.Aliases {
			known[fold(a)] = true
		}
	}
	var added []string
	for _, a := range attendees {
		name := strings.TrimSpace(a)
		if name == "" || known[fold(name)] {
			continue
		}
		known[fold(name)] = true
		r.People = append(r.People, Person{Name: name})
		added = append(added, name)
	}
	return added
}

// Save validates and writes the registry with mode 0600, atomically
// (temp file + rename). It writes only the registry file.
func (r *Registry) Save() error {
	if r.path == "" {
		return errors.New("registry has no path")
	}
	if err := r.Validate(); err != nil {
		return fmt.Errorf("refusing to save invalid registry: %w", err)
	}
	data, err := yaml.Marshal(fileFormat{People: r.People})
	if err != nil {
		return fmt.Errorf("encode registry: %w", err)
	}
	dir := filepath.Dir(r.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create registry dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".people-*.tmp") // created 0600
	if err != nil {
		return fmt.Errorf("create temp registry: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return fmt.Errorf("write registry: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("close registry: %w", err)
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("chmod registry: %w", err)
	}
	if err := os.Rename(tmpName, r.path); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("replace registry: %w", err)
	}
	return nil
}

func fold(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
