# Decisions

## a. Duplicates after a lost response

POST is not idempotent and a database cannot be found by name, so a failed POST
tells me nothing. Before every POST the controller writes `phase=Creating` to
status with `Status().Update`, which carries the resourceVersion: a stale cache
gives a conflict and the POST is never sent. Then:

- 201: save the id.
- 400 or 503: nothing was created (503 is rejected before processing), so the
  intent is rolled back or the resource fails.
- anything else (500, timeout, reset, unreadable body): `Unknown`.

A resource found in `Creating` without an id after a restart is treated the
same way. `Unknown` and `Failed` are terminal: the controller never POSTs again.
I chose "at most one database" over "at least one".

Tested with failure injection: 10 resources at 50% lost responses and 30% 503
gave 5 in `Unknown` and no name with more than one database in `/_debug`. Six
`kill -9` runs at default rates also gave no duplicates, but in all six the id
was already saved, so they only prove restart recovery. The dangerous window
(intent written, id not yet saved) I reproduced by hand: a resource in
`Creating` with no id went to `Unknown`, no POST was sent, and no database
appeared in `/_debug`. At default rates one of my test resources also ended in
`Unknown`, so this happens without injected failures.

Remaining risk: (1) a database whose response was lost exists with no owner
and no id, and the API cannot find it; (2) a false `Unknown` when the process
dies before the POST, because the two cases look identical; (3) the same as (1)
if saving the id after a 201 fails (logged loudly). Mitigation: a human finds
the id with the support tool and sets the `demo.example.com/adopt-id`
annotation; the controller checks that the database exists and carries the
resource's name before trusting it.

## b. What I would change in the API

1. An idempotency key on POST (for example `Idempotency-Key: <CR uid>`), so a
   retry returns the same database. This removes `Unknown` almost entirely.
2. Lookup by name (`GET /databases?name=`), so orphans can be found.

To argue for it to a team with its own backlog: show the cost to them, not to
me. Today every client must choose between leaking paid databases and creating
duplicates, and about 15% of creates are affected. The key is small (a
key-to-id table with a TTL), standard, and backwards compatible as an optional
header. I would start with the key alone and offer to write the spec.

## c. Failing deletes

I block. A failed DELETE returns an error, the finalizer stays, and
controller-runtime retries with backoff; 404 counts as success. DELETE is
irreversible and the API has no listing, so letting the resource go would leak
a database with no id on record. A stuck resource is visible and fixable by
hand (delete the database, then remove the finalizer); a leaked database is
neither. One exception: with no id (`Unknown`) there is nothing to delete, so
the finalizer is released with a warning in the log. Not done: a retry cap, a
condition or event showing that deletion is failing.

## d. Editing sizeGB

`sizeGB` has the validation rule `self == oldSelf`, so the Kubernetes API server
rejects the edit at `kubectl apply` with "spec.sizeGB: Invalid value: 50: sizeGB
is immutable". The controller never sees it and no state diverges. To change
the size, delete and recreate. I rejected accepting the edit with a warning
condition because the spec would say 50 while the database is 20.

## e. Left out, and next

- Tests of the reconcile side effects (intent written before POST). Only
  `decide()` is unit tested; the rest I checked by hand with failure injection.
  Next: envtest with a fake provisioner client.
- Adoption is unit tested at the decision level and only partly exercised by
  hand.
- Delete retry cap, plus Events and a condition for stuck deletes.
- The provisioner URL is hard-coded; it should be a flag.
- Metrics, webhooks, multi-namespace and hardening, as the task allows.

First next step outside the code: ask for the idempotency key (b).