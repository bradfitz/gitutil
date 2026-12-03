// Copyright 2026 Brad Fitzpatrick. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// The git-reword command changes the commit message of the commit at
// the tip of a named branch, without checking it out.
//
// Usage:
//
//	git reword [-m message] BRANCH
//
// Without -m, the existing message is opened in $GIT_EDITOR.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var msgFlag = flag.String("m", "", "new commit message; if empty, an editor is opened")

func main() {
	log.SetFlags(0)
	log.SetPrefix("git-reword: ")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: git reword [-m message] BRANCH\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}

	branch := flag.Arg(0)
	ref := "refs/heads/" + branch

	oldb, err := git(nil, "show-ref", "--verify", "--hash", ref)
	if err != nil {
		log.Fatalf("invalid branch: %s", branch)
	}
	old := string(bytes.TrimSpace(oldb))
	typ, err := git(nil, "cat-file", "-t", old)
	if err != nil || string(bytes.TrimSpace(typ)) != "commit" {
		log.Fatalf("not a commit: %s", branch)
	}

	raw, err := git(nil, "cat-file", "commit", old)
	if err != nil {
		log.Fatal(err)
	}
	i := bytes.Index(raw, []byte("\n\n"))
	if i < 0 {
		log.Fatalf("malformed commit object %s", old)
	}
	headers, message := raw[:i], raw[i+2:]

	for _, line := range strings.Split(string(headers), "\n") {
		if strings.HasPrefix(line, "gpgsig ") || strings.HasPrefix(line, "gpgsig-sha256 ") {
			log.Fatal("cannot reword a signed commit without invalidating its signature")
		}
	}

	var newMessage []byte
	if isFlagSet("m") {
		newMessage = []byte(*msgFlag)
		if !bytes.HasSuffix(newMessage, []byte("\n")) {
			newMessage = append(newMessage, '\n')
		}
	} else {
		newMessage, err = editMessage(message)
		if err != nil {
			log.Fatal(err)
		}
	}

	if bytes.Equal(newMessage, message) {
		return
	}
	if len(bytes.TrimSpace(newMessage)) == 0 {
		log.Fatal("aborting due to empty commit message")
	}

	var obj bytes.Buffer
	obj.Write(headers)
	obj.WriteString("\n\n")
	obj.Write(newMessage)
	newb, err := git(obj.Bytes(), "hash-object", "-t", "commit", "-w", "--stdin")
	if err != nil {
		log.Fatal(err)
	}
	newHash := string(bytes.TrimSpace(newb))

	if _, err := git(nil, "update-ref", "-m", "commit: reword", ref, newHash, old); err != nil {
		log.Fatal(err)
	}

	fmt.Printf("%s: %s -> %s\n", branch, old[:12], newHash[:12])
}

// editMessage writes msg to a temp file, runs the user's git editor
// on it, and returns the edited contents.
func editMessage(msg []byte) ([]byte, error) {
	editorb, err := git(nil, "var", "GIT_EDITOR")
	if err != nil {
		return nil, err
	}
	editor := strings.TrimSpace(string(editorb))

	tmp, err := os.MkdirTemp("", "git-reword")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	path := filepath.Join(tmp, "COMMIT_EDITMSG")
	if err := os.WriteFile(path, msg, 0600); err != nil {
		return nil, err
	}

	// Like git itself, run the editor via the shell so that
	// GIT_EDITOR values containing arguments work.
	cmd := exec.Command("sh", "-c", editor+` "$1"`, "editor", path)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("editor %q failed: %v", editor, err)
	}
	return os.ReadFile(path)
}

// git runs git with the given arguments and optional stdin,
// returning its stdout. On failure, the error includes git's stderr.
func git(stdin []byte, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, bytes.TrimSpace(stderr.Bytes()))
	}
	return out, nil
}

func isFlagSet(name string) bool {
	set := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}
