package client

import "crypto/tls"

func configs() []*tls.Config {
	// ruleid: a-tls-connection-keeps-the-post-quantum-key-exchange
	narrowed := &tls.Config{MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519}}

	later := &tls.Config{MinVersion: tls.VersionTLS12}
	// ruleid: a-tls-connection-keeps-the-post-quantum-key-exchange
	later.CurvePreferences = []tls.CurveID{tls.CurveP256}

	// ruleid: a-tls-connection-keeps-the-post-quantum-key-exchange
	capped := &tls.Config{MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12}

	// ok: a-tls-connection-keeps-the-post-quantum-key-exchange
	defaults := &tls.Config{MinVersion: tls.VersionTLS13, ServerName: "example.invalid"}

	// ruleid: a-tls-connection-keeps-the-post-quantum-key-exchange
	newest := &tls.Config{MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS13}

	floor := &tls.Config{}
	// ruleid: a-tls-connection-keeps-the-post-quantum-key-exchange
	floor.MaxVersion = tls.VersionTLS13
	// ok: a-tls-connection-keeps-the-post-quantum-key-exchange
	floor.MinVersion = tls.VersionTLS13

	return []*tls.Config{narrowed, later, capped, defaults, newest, floor}
}
