# Dashboard

Rules for the page that `fedor dashboard` serves and for its text form,
`fedor dashboard --text`. They add to the root
[AGENTS.md](../AGENTS.md). They cover this directory, `internal/dashboard/`, and
`internal/cli/dashboard*.go`. Why the page exists is in
[the decision](../docs/decisions/20261229-dashboard-is-local-and-only-reads.md),
and why it has a text form is in
[another one](../docs/decisions/20261229-dashboard-has-a-text-form.md).

## Principles

1. **It only reads.** No request changes a file, a task, or GitHub. The server
   answers `GET` and nothing else. To act, a person uses a `fedor` command or
   GitHub.
2. **It stays on this machine.** The server listens on the loopback address and
   refuses other host names. No flag opens it to a network. The page loads
   nothing foreign.
3. **It costs nothing.** A snapshot comes from files under `~/.fedor`. It starts
   no program and spends no GitHub request or session. When nobody looks,
   nothing is read.
4. **It adds no truth.** The program decides health, state, and who has to act,
   with the same code as `fedor status`. The page chooses words, order, and
   color. What the program does not know, the page leaves out or names. It
   never guesses.
5. **A person comes first.** What waits for a person stands above the rest. Old
   data is marked as old. An empty section says why it is empty.
6. **Foreign text stays text.** Titles, reasons, and logs come from GitHub and
   from agents. Build elements with `h()`. Links are built only by `github()`.
   The content policy allows no inline code and no inline style. In the
   terminal, build lines from `part`: only `render()` colors them, and it takes
   control characters out.
7. **Everybody can use it.** The keyboard is enough. Color never carries a
   meaning alone. The page works at a width of 360 pixels. An update moves
   neither the focus nor typed text. The text form fits any size of terminal,
   and in a pipe it prints once without colors.
8. **It stays small.** The page has no runtime dependency and no framework. A
   new development dependency needs a reason in its pull request.

9. **Both forms say the same.** They use one snapshot and the same words. What
   is added to one is added to the other.

## Parts

| File                             | Work                                                 |
| -------------------------------- | ---------------------------------------------------- |
| `src/model.ts`                   | The types of the snapshot                            |
| `src/view.ts`, `format.ts`       | Snapshot in, description of elements out; no DOM     |
| `src/node.ts`, `src/dom.ts`      | `h()`, and the only code that writes to the page     |
| `src/main.ts`                    | The stream, and the choices of the person            |
| `test/snapshot.json`             | The contract between the program and the page        |
| `test/shown.json`                | What both forms must say about that snapshot         |
| `internal/cli/dashboard_text.go` | The text form: snapshot in, lines out                |
| `internal/cli/dashboard_live.go` | Its keys, and the only code that draws on a terminal |

To add a field, add it to `boardState` in Go, to `model.ts`, and to
`snapshot.json`. A test on each side fails until all three agree. When a person
should see it, add its words to `shown.json` and to both forms.

## Quality gates

The text form is Go, so `make ci` holds all of its gates: the shared phrases, a
run on a real pseudo-terminal, lines that never exceed the width, and full
coverage. The other gates:

| Gate                                                                                         | Command                  | Hook | CI  |
| -------------------------------------------------------------------------------------------- | ------------------------ | ---- | --- |
| Format, by the formatter of the repository                                                   | `make fmt-check`         | yes  | yes |
| Program: contract, no write, no outside call, no secret, foreign host refused, full coverage | `make test cover-check`  | part | yes |
| Strict types, without unchecked access                                                       | `make dashboard-check`   | no   | yes |
| Lint: no warning, complexity at most 15, no way to write markup                              | `make dashboard-check`   | no   | yes |
| Unit tests: every line and function of the views, 95% of branches                            | `make dashboard-check`   | no   | yes |
| Size: the whole page stays under `size.limit` bytes                                          | `make dashboard-check`   | no   | yes |
| Browser tests against the built `dist/fedor`: updates, keyboard, lost connection             | `make dashboard-browser` | no   | yes |
| Accessibility without a violation, wide and narrow, and no console error or foreign request  | `make dashboard-browser` | no   | yes |

`make dashboard` runs the last six. They need Node, so they are apart from
`make ci`. A build and a release need no Node.

- Do not lower a gate to pass it. Raising `size.limit` needs a reason in the
  pull request.
- Do not switch a rule off for a line. Change the code or the rule.
- A changed look needs a check by eye, on a wide and a narrow window. Say in
  the pull request what you looked at.
- On a new machine the browser tests need a browser once:
  `npx playwright install chromium` in this directory.
