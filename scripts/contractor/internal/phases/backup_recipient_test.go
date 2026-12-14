package phases

import (
	"strings"
	"testing"

	"homelab/contractor/config"
	"homelab/contractor/internal/run"
)

// A backup is kept for years, so it is encrypted to a post-quantum recipient:
// a classic X25519 one is refused where age is called, before the state is
// pulled, and a post-quantum one is used. Ciphertext recorded today is read by
// whatever can read it later (epoch 05, the rebuild).
func TestABackupIsEncryptedOnlyToAPostQuantumRecipient(t *testing.T) {
	for _, tc := range []struct{ name, recipient string }{
		{"classic", "age1qyqszqgpqyqszqgpqyqszqgpqyqszqgpqyqszqgpqyqszqgpqyqs3290gq"},
		{"an ssh key", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample"},
		{"a post-quantum prefix not at the start", "x-age1pq1recipient"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, calls := fakeTools(t, map[string]string{"state": realisticState, "listing": `[]`})
			ctx := (&run.Context{Site: "site0"}).In(run.Root{Name: config.ClusterRoot, Dir: dir})
			err := backupRoot(ctx, backupsOf(t, config.ClusterRoot), tc.recipient, "20261001-120000")
			if err == nil || !strings.Contains(err.Error(), "age-keygen -pq") {
				t.Fatalf("a %s recipient was not refused with the way to make one: %v", tc.name, err)
			}
			if got := calls(); got != "" {
				t.Errorf("something ran before the refusal:\n%s", got)
			}
		})
	}
	t.Run("post-quantum", func(t *testing.T) {
		if err := postQuantumRecipient(" age1pq1recipient\n"); err != nil {
			t.Errorf("a post-quantum recipient was refused: %v", err)
		}
	})
}
