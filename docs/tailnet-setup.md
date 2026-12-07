# One-time tailnet setup

Do this **once per tailnet**, before the first deployment into it. It is not
part of ignition, and deliberately so: the policy below belongs to the tailnet,
not to any one site. If every deployment managed it, each site would overwrite
the policy that every other site depends on.

Whose tailnet this is depends on the engagement:

- **Your own tailnet** for labs, demos and anything you keep. Set this up once
  and never again.
- **The client's tailnet** for work they own and keep after you leave. Ask for
  access before the visit, the same way you would ask for VPN credentials.

## 1. Policy file

In the Tailscale admin console, open **Access controls** and merge these two
blocks into the policy. Do not replace the whole file unless you know what the
existing rules do.

```jsonc
{
  // Who may apply the router tag. Narrow this from autogroup:admin if the
  // tailnet has operators who should not be able to route subnets.
  "tagOwners": {
    "tag:homelab-router": ["autogroup:admin"],

    // The development workstation. Tagged rather than left owned by whoever
    // enrolled it, because a user-owned device's node key expires - 180 days
    // by default - and it then leaves the tailnet silently. A workstation that
    // drops off cannot reach the hypervisor, and every local `build-site` or
    // `demolish-site` hangs on a provider call with no error, which is a failure
    // that has already cost a day once.
    //
    // Deliberately not the router tag. That tag is what autoApprovers trusts
    // to advertise subnet routes; a workstation wearing it could claim
    // 10.0.0.0/8 and hijack a site.
    "tag:homelab-workstation": ["autogroup:admin"],
  },

  // Routes advertised by a node carrying the router tag are approved with no
  // human in the loop. This is what stops ignition silently hanging on an
  // unapproved subnet route.
  //
  // Each site advertises its whole /16 (see sites[] in the config), so covering
  // 10.0.0.0/8 here means adding a site never requires editing this policy
  // again. The tag is what constrains this, not the range: only nodes you
  // have tagged as routers can advertise anything at all.
  "autoApprovers": {
    "routes": {
      "10.0.0.0/8": ["tag:homelab-router"],
    },
  },
}
```

If you would rather be precise than convenient, list each site's /16
individually (`10.10.0.0/16`, `10.20.0.0/16`, ...) instead. That costs a policy
edit per new site and buys a smaller blast radius if a router is compromised.

> **Subnet collisions.** Two sites on one tailnet advertising overlapping
> ranges collide, and traffic goes to whichever route the tailnet resolves
> first. Each site declares its own octet and owns `10.<octet>.0.0/16`;
> uniqueness is asserted at plan time, so a collision fails before it can
> reach the tailnet.

## 2. OAuth client

**Settings → OAuth clients → Generate.**

| Setting | Value                                    |
| ------- | ---------------------------------------- |
| Scope   | write access to auth keys                |
| Tags    | `tag:homelab-router`, `tag:homelab-node` |

**Both tags.** The client mints two keys: one for the hypervisor acting as a
subnet router, and one that puts the cluster nodes on the tailnet. A client
scoped to only the router tag fails the second with `Failed to create key`,
which is not obviously about tags at all. Tailscale does not let you edit a
client'"'"'s tags after it is generated - add a tag means generate a new client
and replace the credentials in the vault.

The tag must already exist in `tagOwners` from step 1, or it cannot be
selected here. That ordering is why the policy comes first.

An OAuth client is used rather than a long-lived auth key because auth keys
expire after 90 days at most. A pre-baked key becomes an expired-credential
failure at a client site; an OAuth client does not expire and mints a fresh
key on every run.

Note the client ID and secret — the secret is shown once.

## 3. Store the credentials

Put them wherever that engagement's secrets live, matching the paths in
`config/management.tpl.json`:

```text
overlay_network/provider        tailscale
overlay_network/client_id
overlay_network/client_secret
```

### About `domain`

Tailscale calls your whole network a **tailnet**, and `domain` is its name.
The admin console shows it at the top, and it looks like one of:

| Form                | When                                        |
| ------------------- | ------------------------------------------- |
| `tail1a2b3c.ts.net` | the default, auto-generated                 |
| `example.com`       | a custom domain or Google Workspace tailnet |
| `someuser.github`   | a GitHub-backed account                     |

**It is `-`, written in `config/management.tpl.json`, not in the vault.** The
API accepts `-` as "whichever tailnet the credential belongs to", and an OAuth
client belongs to exactly one tailnet by construction, so `-` is always correct
here. Naming the tailnet explicitly only matters for a personal API key with
access to several, which this project does not use.

It is not a secret, and it may not be a vault value: a job's commands run with
every value the vault holds masked in what they print (#970), and a value of
`-` would hide every hyphen in every log.

Ignition takes it from there.
`modules/infrastructure/cluster/overlay-network.tf` mints a tagged key per run;
the playbook logs the hypervisor in with it; the policy above approves the
advertised route automatically.
