package phases

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"homelab/contractor/config"
	"homelab/contractor/internal/run"
)

// Backup encrypts the state and pushes it off-site to Cloudflare R2.
func Backup(ctx *run.Context) error {
	run.WritePhase("Backup", "Encrypt the state and push it off-site to Cloudflare R2.")

	cfg, err := config.LoadRendered(ctx.ConfigRendered)
	if err != nil {
		return err
	}

	recipient := strings.TrimSpace(cfg.StateBackup.Recipient)
	if recipient == "" {
		return fmt.Errorf(`no 'state_backup.recipient' in the rendered config.

State is never uploaded in plaintext. Generate a key pair once for the whole
estate - not one per site:

    age-keygen -pq -o state-backup.key

It prints the PUBLIC recipient (the 'age1pq1...' line): put it in 1Password at
%s. The private identity is written only into the file
(the 'AGE-SECRET-KEY-PQ-1...' line): put it at %s with
the 1Password app, check the pair, and only then shred the file. The
automation only ever needs the public half - it can write backups but cannot
read them back.`, BackupRecipientRef, BackupIdentityRef)
	}

	for _, tool := range []string{"age", "rclone"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("'%s' not found on PATH", tool)
		}
	}

	// Resolved for every root before any work, so a missing credential stops
	// the run rather than the upload. The same call Restore makes - see
	// StateBackupLocation.
	locations := map[string]config.StateBackups{}
	for _, root := range ctx.Roots() {
		loc, err := config.StateBackupLocation(cfg, ctx.Site, root.Name)
		if err != nil {
			return err
		}
		locations[root.Name] = loc
	}

	stamp := time.Now().Format("20060102-150405")

	// Pull from whichever backend is currently authoritative. After the
	// Migrate phase that is Postgres, which is exactly what we want to back
	// up - the local file is already gone by then.
	//
	// The plaintext never becomes a file. It used to: state was written to
	// /tmp, age-encrypted from there, and both removed in a defer. That is
	// the weaker shape, and it is the one this project's own rule argues
	// against - deleting a file assumes the delete happens, that nothing
	// copied it first, and that no crash dump or snapshot caught it in
	// between. Piping it into age's stdin makes all three assumptions
	// unnecessary. The buffer is wiped as soon as age has consumed it.
	// The workspace has to be able to reach the state before it can pull it.
	//
	// `task backup-state` and the nightly tier both run this phase on its own,
	// on a workspace that has never been initialised - so `tofu state pull`
	// failed with "Required plugins are not installed", naming all five
	// providers. A phase that is documented as runnable on its own has to
	// establish its own preconditions, which is the same rule the sterilize
	// exemption landed on from the other direction.
	if err := attachIfDetached(ctx); err != nil {
		return err
	}

	// Both roots, each to its own folder. A backup that covered one of a
	// site's two states would be worse than the single state it replaced:
	// it would look complete.
	for _, root := range ctx.Roots() {
		if err := backupRoot(ctx.In(root), locations[root.Name], recipient, stamp); err != nil {
			return fmt.Errorf("the %s root: %w", root.Name, err)
		}
	}

	run.Ok("encrypted state backed up to Cloudflare R2")

	// The private identity is deliberately absent from the config contract and
	// from OpenTofu: this program writes backups on every run and reads one
	// only when a human asks it to, from `-restore` and nowhere else.
	fmt.Printf(`
  To bring this back after a total loss, on a machine with vault access
  (an 'op signin' session, or OP_SERVICE_ACCOUNT_TOKEN exported):

    ./toolshed/contractor restore -site %s

  It fetches the identity from %s, decrypts, checks that what
  came back is state describing something, and pushes it through the encrypted
  backend. It refuses if local state already exists.

`, ctx.Site, BackupIdentityRef)

	return nil
}

// backupRoot encrypts the state of the root ctx runs in and uploads it to
// that root's folder.
func backupRoot(ctx *run.Context, backups config.StateBackups, recipient, stamp string) error {
	if err := postQuantumRecipient(recipient); err != nil {
		return err
	}
	// Only the ciphertext ever becomes a file. The plaintext is held in
	// memory and piped straight into age.
	//
	// Created here rather than named here, and the difference is the point.
	// A path built from the timestamp is predictable, and it lands in a
	// directory shared with every other account on the machine - including
	// the unprivileged one this estate deliberately confines an agent to.
	// Worse, age creates its --output file honouring the caller's umask, so
	// under either common default (0022 or 0002) the encrypted state of the
	// entire estate arrived world-readable. Ciphertext is not an excuse: handing any
	// account an offline copy of the estate's state is precisely what the
	// privilege boundary exists to prevent, and it only has to hold until
	// the recipient half leaks once. os.CreateTemp gives an unpredictable
	// name at 0600, which is what the two other temp files in this program
	// (the kubeconfig in health.go, the identity in restore.go) already do.
	tmp, err := os.CreateTemp("", fmt.Sprintf("tofu-state-%s-%s-*.json.age", ctx.Name, stamp))
	if err != nil {
		return fmt.Errorf("creating the temporary ciphertext file: %w", err)
	}
	tmpCipher := tmp.Name()
	defer os.Remove(tmpCipher)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("securing the temporary ciphertext file: %w", err)
	}
	// Closed, not written through: age opens the path itself. Truncating an
	// existing file leaves its mode alone, so the 0600 set here survives.
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing the temporary ciphertext file: %w", err)
	}

	run.Info("pulling the " + ctx.Name + " root's state")
	state, err := run.CmdOutputBytes(ctx.Dir, "tofu", "state", "pull")
	defer run.Wipe(state)
	if err != nil {
		return fmt.Errorf("tofu state pull: %w", err)
	}
	if len(state) < 100 {
		return fmt.Errorf("state pull returned only %d bytes - refusing to upload it", len(state))
	}

	recipientPreview := recipient
	if len(recipientPreview) > 20 {
		recipientPreview = recipientPreview[:20]
	}
	run.Info("encrypting to " + recipientPreview + "...")
	if err := run.CmdStdin(ctx.Dir, state, "age",
		"--recipient", recipient, "--output", tmpCipher); err != nil {
		return fmt.Errorf("age encrypt: %w", err)
	}
	run.Wipe(state)

	// The state bucket and the state credential, which are now two separate
	// facts rather than one.
	//
	// These dumps used to sit beside the database's own WAL archive, and the
	// two are the estate's two recovery layers: the database backups restore
	// into a running cluster, and this is what rebuilds the cluster that
	// database lives in. Sharing a bucket meant sharing a credential, so the
	// key that sits permanently in a cluster Secret could delete the copy that
	// exists to survive that cluster being lost. It also meant demolish
	// destroyed these, because it empties the bucket it is about to delete
	// (#94).
	rcloneEnv := backups.Env

	// The folder survives the move even though the bucket now holds nothing
	// else. The provider split gives this root two states rather than one -
	// infrastructure and platform - and each wants its own folder here, so
	// flattening now would only have to be undone. See 02-abstraction.md.
	dest := backups.Folder
	// What it is and when, and not where. A bucket is named for the
	// organisation and the site, both vault values, and this line is public
	// wherever a converge runs in Actions (#651).
	run.Info(fmt.Sprintf("uploading the %s root's state backup, taken %s", ctx.Name, stamp))
	if err := run.CmdEnv(ctx.Dir, rcloneEnv, "rclone", "--log-level", "ERROR", "copyto", tmpCipher, fmt.Sprintf("%s/%s.tfstate.age", dest, stamp)); err != nil {
		return fmt.Errorf("rclone upload (timestamped): %w", err)
	}
	run.Info("updating the copy a restore reads first")
	if err := run.CmdEnv(ctx.Dir, rcloneEnv, "rclone", "--log-level", "ERROR", "copyto", tmpCipher, backups.Latest); err != nil {
		return fmt.Errorf("rclone upload (latest): %w", err)
	}

	pruneOldBackups(ctx, rcloneEnv, dest, stamp)
	return nil
}

// attachIfDetached initialises the workspace against the state database, but
// only when it is not initialised already.
//
// Conditional, and that is load-bearing rather than an optimisation. In a full
// ignition this phase runs after Migrate and BEFORE Sterilize, so the local
// state file is still on disk - and TakeOver deliberately refuses to run when it
// is, because a workspace holding local state is mid-ignition and attaching on
// top of it would leave two states describing one estate. Calling TakeOver
// unconditionally here would break the ignition path to fix the standalone one.
//
// So the question asked is the narrow one: has anything initialised this
// workspace? A full run reached here through Migrate and has; a standalone
// backup on a sterilized workspace has not.
func attachIfDetached(ctx *run.Context) error {
	if !needsAttach(ctx.Dir) {
		return nil
	}
	run.Info("workspace is not initialised - attaching to the state database first")
	return TakeOver(ctx)
}

// needsAttach reports whether the workspace has no provider plugins installed.
//
// .terraform/providers is what `tofu init` populates and what `tofu state pull`
// needs; the directory alone is not enough, because a workspace can carry a
// .terraform holding only a backend record.
func needsAttach(clusterDir string) bool {
	entries, err := os.ReadDir(filepath.Join(clusterDir, ".terraform", "providers"))
	return err != nil || len(entries) == 0
}

// postQuantumRecipient refuses a recipient that is not age's hybrid ML-KEM
// one. A backup is kept for years, and ciphertext recorded now is read by
// whatever can read it later, so the key it is encrypted to has to outlast a
// quantum computer as well as a leak (epoch 05, the rebuild). age writes the
// post-quantum kind as age1pq1..., from v1.3.0.
func postQuantumRecipient(recipient string) error {
	if strings.HasPrefix(strings.TrimSpace(recipient), "age1pq1") {
		return nil
	}
	return fmt.Errorf(`the state-backup recipient is not post-quantum, and a backup is not encrypted to it.

A backup outlives the key it is encrypted to by years, so it is encrypted to
age's hybrid ML-KEM recipient, which begins 'age1pq1'. Make one, with age
v1.3.0 or later:

    age-keygen -pq -o state-backup.key

It prints the PUBLIC recipient: put it in 1Password at %s.
The private identity is written only into the file (the
'AGE-SECRET-KEY-PQ-1...' line). Move the old identity at %s
to a field of its own, where it still reads every backup made before, put
the new one in its place with the 1Password app, check the pair, and only
then shred the file.`, BackupRecipientRef, BackupIdentityRef)
}
