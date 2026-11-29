package releaseversion

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type Bump uint8

const (
	BumpPatch Bump = iota + 1
	BumpMinor
	BumpMajor
)

type Version struct {
	Major uint64
	Minor uint64
	Patch uint64
}

var (
	stableTagPattern  = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	commitHeader      = regexp.MustCompile(`^([a-z][a-z0-9-]*)(?:\([^)]+\))?(!)?:\s+\S`)
	breakingFooter    = regexp.MustCompile(`(?m)^BREAKING(?: CHANGE|-CHANGE):\s*\S`)
)

func ParseTag(tag string) (Version, error) {
	parts := stableTagPattern.FindStringSubmatch(tag)
	if parts == nil {
		return Version{}, fmt.Errorf("invalid stable SemVer tag %q", tag)
	}

	values := make([]uint64, 3)
	for index, part := range parts[1:] {
		value, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return Version{}, fmt.Errorf("parse version component %q: %w", part, err)
		}
		values[index] = value
	}

	return Version{Major: values[0], Minor: values[1], Patch: values[2]}, nil
}

func (version Version) String() string {
	return fmt.Sprintf("%d.%d.%d", version.Major, version.Minor, version.Patch)
}

func (version Version) Next(bump Bump) (Version, error) {
	switch bump {
	case BumpMajor:
		if version.Major == ^uint64(0) {
			return Version{}, errors.New("major version overflow")
		}
		return Version{Major: version.Major + 1}, nil
	case BumpMinor:
		if version.Minor == ^uint64(0) {
			return Version{}, errors.New("minor version overflow")
		}
		return Version{Major: version.Major, Minor: version.Minor + 1}, nil
	case BumpPatch:
		if version.Patch == ^uint64(0) {
			return Version{}, errors.New("patch version overflow")
		}
		return Version{Major: version.Major, Minor: version.Minor, Patch: version.Patch + 1}, nil
	default:
		return Version{}, fmt.Errorf("unsupported version bump %d", bump)
	}
}

func BumpFromMessages(messages []string) (Bump, error) {
	if len(messages) == 0 {
		return 0, errors.New("no commits since the last release")
	}

	// Default to patch so every main-branch push produces a release, including
	// docs, CI, test, and maintenance commits.
	bump := BumpPatch
	for _, message := range messages {
		header := strings.SplitN(strings.TrimSpace(message), "\n", 2)[0]
		parts := commitHeader.FindStringSubmatch(header)
		if parts == nil {
			continue
		}

		if parts[2] == "!" || breakingFooter.MatchString(message) {
			return BumpMajor, nil
		}
		if parts[1] == "feat" && bump < BumpMinor {
			bump = BumpMinor
		}
	}

	return bump, nil
}
