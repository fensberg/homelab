// Package signature says whether main published something this repository
// takes from the registry, which any workflow on any branch can write to.
package signature

import (
	"errors"
	"os"
	"os/exec"
	"strings"

	"homelab/details/repopath"
)

// VerifyScript checks the signature on what SUBJECT names. It exits 1 for one
// main did not sign, and otherwise fails when that could not be told.
const VerifyScript = "scripts/tasks/signature/verify.sh"

// ByMain says whether main signed subject, or fails when nobody could tell.
//
// The script is not handed the tokens this runs beside: the packages are
// public, and one of those tokens merges without a review.
func ByMain(subject string) (bool, error) {
	root, err := repopath.Root()
	if err != nil {
		return false, err
	}
	cmd := exec.Command(VerifyScript)
	cmd.Dir, cmd.Stderr = root, os.Stderr
	for _, v := range os.Environ() {
		if name, _, _ := strings.Cut(v, "="); !strings.HasSuffix(name, "TOKEN") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "SUBJECT="+subject)
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}
