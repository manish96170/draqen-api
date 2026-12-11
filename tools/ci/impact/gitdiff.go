package main

import "strings"

// ChangedFiles lists the paths changed between the merge base of base and head and head, deletions and renames (both
// names) included.
func ChangedFiles(root, base, head string) ([]string, error) {
	out, err := run(root, "git", "diff", "--name-only", "--no-renames", "-z", base+"..."+head)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

func commitMessages(root, base, head string) (string, error) {
	return run(root, "git", "log", "--format=%B", base+".."+head)
}

// HasFullToken reports whether a commit message holds the token [ci full] (any case).
func HasFullToken(messages string) bool {
	return strings.Contains(strings.ToLower(messages), "[ci full]")
}
