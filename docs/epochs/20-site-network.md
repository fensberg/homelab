# Epoch 20 — Site Network (working title)

- **Tier / path:** not decided. Each site's own scope, beside
  `management/hypervisor/`
- **Branch:** one per piece, from `main`
- **PR:** one per piece
- **Status:** Proposed 2026-12-29. No design is agreed, and its place in the
  order is not set
- **Closed:**

## Goal

The network a site's machines are plugged into is described by this
repository: its router, its switches, its wireless and the rules between them.
At the end nothing on them was set by hand and left for nobody to read, a
second site's network can be set up from the same description, and a setting
that is changed by hand is found.

## Why

Everything above the router is in code, and the router is not. The estate
leans on it all the same:

- A port forward, for a workload that needs one, is opened on it by hand,
  because nothing here can ([03](03-workload.md)).
- What the workstation can reach depends on which network each machine is on,
  and a static route works only within one ([01](01-ignition.md)).
- Web traffic is to be inspected there, and this repository does not set it
  (#731).

## Scope

In scope:

- What the site's network has today is read, and each setting is declared or
  removed
- The networks and what may pass between them: the hypervisor, the
  workstation, and everything else in the building
- The addresses, names and routes the site relies on
- Changes made by hand are found

Explicitly out of scope (and which epoch owns it instead):

- The domain, its public records and the vendor's account that holds them:
  [12](12-vendor-account.md). That is one account for the whole estate. A
  network belongs to one site, and so does the key to it
- Who may reach what, by name and by person: [09](09-access.md)
- Inspecting web traffic at the router (#731): [09](09-access.md). It needs
  this first
- The networks inside the hypervisor and the cluster, which are in code. Who
  owns routing among them is #1072

## To decide

1. **What holds the settings.** A provider for OpenTofu, or the maker's own
   interface called another way. Whoever publishes it is a new supplier, and
   gets a key to the network, so it is looked at as one.
2. **What the key may do.** Its worst use is written down first: whoever can
   set the router can cut the site off, or let somebody in.
3. **How a wrong change is undone.** A change to the network can cut off the
   program that made it. It must be put back with nobody on site, or be made
   only by somebody who is.
4. **Who applies it.** The site's runner is behind the router it would be
   changing.
5. **What stays by hand.** A new router has to be reachable before anything
   can set it, so there is a floor, as there is for a hypervisor.
6. **How the addresses and names stay out of the repository,** which is
   public.

## Decisions

### The vendor's account is not part of this

**Proposed (2026-12-29), and the operator's to confirm:** the domain and its
account stay in [12](12-vendor-account.md), and this epoch is the site's
network alone.
**Because:** 12 already describes that work. The two have different scopes,
keys and lifetimes: one account serves the estate, and each site has a network.
**Rejected:** one epoch for both, which would write the same work down twice.

## Outcome

## Deferred

## Gotchas
