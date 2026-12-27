# SDLC

A ticket is ready for work when a person with write access sets the `go`
label, or comments `/go`.

A ticket with `plan-required` waits for a plan and for `approved` or
`/approve`.

Fedor sets `1. claimed` when it takes a ticket, `2. plan` while a plan
waits, `3. review` when the work is ready for review, `needs-input` when a
person must answer, and `blocked` when it cannot continue.

A pull request branches from `main`, solves one ticket, and links it.

CI is off until the repository turns it on. With CI off, a person merges on
GitHub. With CI on, a pull request is a draft until its checks pass.

Separate review is off unless the repository turns it on. The agent still
checks its own work before the pull request.

Landing waits for a person's `land` command unless the repository turns on
automatic landing together with CI and the path lists. Fedor merges the exact
commit that passed the checks, through its own merge queue. A new commit
passes them again and needs no second command.

Collected issues wait for a person unless that source has `start: auto`.
