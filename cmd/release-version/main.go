package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/christophersjchow/udp-broadcast-relay/internal/releaseversion"
)

const initialVersion = "v0.1.0"

func main() {
	tag, previousTag, err := nextReleaseTag()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	fmt.Printf("tag=%s\nprevious_tag=%s\n", tag, previousTag)
}

func nextReleaseTag() (string, string, error) {
	return nextReleaseTagWithGit(gitOutput)
}

func nextReleaseTagWithGit(git func(...string) (string, error)) (string, string, error) {
	tags, err := git("tag", "--merged", "HEAD", "--sort=-version:refname", "--list", "v*")
	if err != nil {
		return "", "", err
	}

	previousTag := ""
	for _, tag := range strings.Fields(tags) {
		if _, err := releaseversion.ParseTag(tag); err == nil {
			previousTag = tag
			break
		}
	}

	baseTag := previousTag
	rangeSpec := "HEAD"
	if baseTag == "" {
		baseTag = initialVersion
	} else {
		rangeSpec = baseTag + "..HEAD"
	}

	baseVersion, err := releaseversion.ParseTag(baseTag)
	if err != nil {
		return "", "", err
	}

	args := []string{"log", "--format=%B%x00", rangeSpec}
	log, err := git(args...)
	if err != nil {
		return "", "", err
	}

	messages := make([]string, 0)
	for _, message := range strings.Split(log, "\x00") {
		message = strings.TrimSpace(message)
		if message != "" {
			messages = append(messages, message)
		}
	}

	bump, err := releaseversion.BumpFromMessages(messages)
	if err != nil {
		return "", "", err
	}

	nextVersion, err := baseVersion.Next(bump)
	if err != nil {
		return "", "", err
	}

	return "v" + nextVersion.String(), previousTag, nil
}

func gitOutput(args ...string) (string, error) {
	output, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return string(output), nil
}
