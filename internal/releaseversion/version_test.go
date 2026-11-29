package releaseversion

import (
	"math"
	"testing"
)

func TestParseTag(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		tag     string
		want    Version
		wantErr bool
	}{
		{name: "stable version", tag: "v1.27.4", want: Version{Major: 1, Minor: 27, Patch: 4}},
		{name: "zero major", tag: "v0.1.0", want: Version{Major: 0, Minor: 1, Patch: 0}},
		{name: "leading zero", tag: "v01.2.3", wantErr: true},
		{name: "missing prefix", tag: "1.2.3", wantErr: true},
		{name: "prerelease", tag: "v1.2.3-rc.1", wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseTag(test.tag)
			if test.wantErr {
				if err == nil {
					t.Fatalf("ParseTag(%q) succeeded; want error", test.tag)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseTag(%q): %v", test.tag, err)
			}
			if got != test.want {
				t.Fatalf("ParseTag(%q) = %#v; want %#v", test.tag, got, test.want)
			}
		})
	}
}

func TestBumpFromMessages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		messages []string
		want     Bump
		wantErr  bool
	}{
		{name: "fix uses patch", messages: []string{"fix: handle interface removal"}, want: BumpPatch},
		{name: "feature uses minor", messages: []string{"feat(config): add a listen address"}, want: BumpMinor},
		{name: "bang uses major", messages: []string{"feat!: change configuration format"}, want: BumpMajor},
		{name: "breaking footer uses major", messages: []string{"refactor: change configuration\n\nBREAKING CHANGE: old environment variable is removed"}, want: BumpMajor},
		{name: "documentation still releases", messages: []string{"docs: clarify VLAN setup"}, want: BumpPatch},
		{name: "highest bump wins", messages: []string{"feat: add an option", "fix: repair refresh"}, want: BumpMinor},
		{name: "no commits", wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, err := BumpFromMessages(test.messages)
			if test.wantErr {
				if err == nil {
					t.Fatal("BumpFromMessages succeeded; want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("BumpFromMessages: %v", err)
			}
			if got != test.want {
				t.Fatalf("BumpFromMessages() = %v; want %v", got, test.want)
			}
		})
	}
}

func TestVersionNext(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		base Version
		bump Bump
		want Version
	}{
		{name: "patch resets nothing", base: Version{Major: 1, Minor: 2, Patch: 3}, bump: BumpPatch, want: Version{Major: 1, Minor: 2, Patch: 4}},
		{name: "minor resets patch", base: Version{Major: 1, Minor: 2, Patch: 3}, bump: BumpMinor, want: Version{Major: 1, Minor: 3}},
		{name: "major resets minor and patch", base: Version{Major: 1, Minor: 2, Patch: 3}, bump: BumpMajor, want: Version{Major: 2}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, err := test.base.Next(test.bump)
			if err != nil {
				t.Fatalf("Next(): %v", err)
			}
			if got != test.want {
				t.Fatalf("Next() = %#v; want %#v", got, test.want)
			}
		})
	}
}

func TestVersionNextRejectsOverflow(t *testing.T) {
	t.Parallel()

	_, err := (Version{Major: math.MaxUint64}).Next(BumpMajor)
	if err == nil {
		t.Fatal("Next() succeeded at major version overflow")
	}
}

func TestVersionString(t *testing.T) {
	t.Parallel()

	got := (Version{Major: 1, Minor: 2, Patch: 3}).String()
	if got != "1.2.3" {
		t.Fatalf("String() = %q; want %q", got, "1.2.3")
	}
}
