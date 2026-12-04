package main

import (
	"errors"
	"strings"
	"testing"
)

func TestNextReleaseTagWithGit(t *testing.T) {
	tests := []struct {
		name         string
		tags         string
		log          string
		tagErr       error
		logErr       error
		wantTag      string
		wantPrevious string
		wantRange    string
		wantError    bool
	}{
		{
			name: "minor bump from latest stable tag", tags: "v1.2.3\nv1.2.2\n",
			log:     "feat: add interface refresh\x00fix: retain source port\x00",
			wantTag: "v1.3.0", wantPrevious: "v1.2.3", wantRange: "v1.2.3..HEAD",
		},
		{
			name: "initial release ignores invalid tags", tags: "v1.0.0-rc.1\nnot-a-tag\n",
			log: "docs: clarify setup\x00", wantTag: "v0.1.1", wantRange: "HEAD",
		},
		{name: "tag lookup fails", tagErr: errors.New("git unavailable"), wantError: true},
		{
			name: "commit lookup fails", tags: "v0.2.0\n", logErr: errors.New("history unavailable"), wantError: true,
		},
		{name: "no commits to release", tags: "v0.2.0\n", log: "\x00\n", wantError: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var logRange string
			fakeGit := func(args ...string) (string, error) {
				if len(args) == 0 {
					t.Fatal("git called without arguments")
				}
				switch args[0] {
				case "tag":
					return test.tags, test.tagErr
				case "log":
					if len(args) < 3 {
						t.Fatalf("git log args = %v, want a range argument", args)
					}
					logRange = args[2]
					return test.log, test.logErr
				default:
					t.Fatalf("unexpected git command: %v", args)
					return "", nil
				}
			}

			gotTag, gotPrevious, err := nextReleaseTagWithGit(fakeGit)
			if test.wantError {
				if err == nil {
					t.Fatal("nextReleaseTagWithGit() succeeded; want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("nextReleaseTagWithGit() error = %v", err)
			}
			if gotTag != test.wantTag || gotPrevious != test.wantPrevious {
				t.Errorf("release = (%q, %q), want (%q, %q)", gotTag, gotPrevious, test.wantTag, test.wantPrevious)
			}
			if logRange != test.wantRange {
				t.Errorf("git log range = %q, want %q", logRange, test.wantRange)
			}
		})
	}
}

func TestGitOutputSuccessAndFailure(t *testing.T) {
	output, err := gitOutput("--version")
	if err != nil {
		t.Fatalf("gitOutput(--version) error = %v", err)
	}
	if !strings.HasPrefix(output, "git version ") {
		t.Errorf("git --version output = %q, want version string", output)
	}

	_, err = gitOutput("__codex_unknown_git_command__")
	if err == nil || !strings.Contains(err.Error(), "git __codex_unknown_git_command__:") {
		t.Errorf("gitOutput() error = %v, want command and exit details", err)
	}
}
