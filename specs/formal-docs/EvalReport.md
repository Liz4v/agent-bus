# Eval Report: Formal docs

> Phase 5: post-implementation evaluation of 8662099 against baseline 1f361bb.
> Evaluator had no access to the coder's reasoning, only the spec, the files and the deviations the coder stated.
> The semantic review was done by this fresh-context evaluator itself; no separate reviewer agent was started.

## Computational Sensors

| Check | Result |
|-------|--------|
| `go vet ./...` and `GOOS=windows go vet ./...` | ✅ clean |
| `gofmt -l .` | ✅ clean |
| `just test` (`-race -cover`) | ✅ all packages pass, `internal/scripttest` included |
| `internal/scripttest` and `skills` at df1c8e5, 99cf2a3, 2c80896 | ✅ pass |
| Coverage | n/a: the only Go changes are a test file and a package comment |
| `claude plugin validate .` | ✅ passes, with one advisory (see below) |
| `docs_check.py` | ✅ two literals missing, both intended (a shell comment whose content is in `operator/hostmaster.md`; an `http://` URL dropped under N1); no paragraph over 110 words |
| Paragraphs over 80 words, table cells over 45 | ✅ none |
| Hermes prompt and both standing instructions | ✅ verbatim |
| `origin/main` against the baseline (README, CLAUDE.md, skills) | ✅ no difference |
| Quickstart commands that need no human or root | ✅ release `install.sh --dir`, unit download, `broker fingerprint` (fails when run at once, as the note says, then works), `broker recover`, all with v0.2.0 |
| Privacy and attribution | ✅ placeholders only, no attribution lines |
| Windows and macOS CI | not run: the branch is not pushed |

## Semantic Evaluation

| Criterion | Verdict | Detail |
|-----------|---------|--------|
| CONTRACT | ✅ | Every listed file exists, `##` headings match the contract, only listed files changed, skills differ on line 8 only |
| BEHAVIOUR | ⚠️ | E3, E6, E7 |
| EDGE CASES | ✅ | All nine are handled |
| TESTS | ✅ | The link test covers the listed cases and passes |
| PATTERNS | ⚠️ | E1, E2 (cohesion), E4, E5 (security statements) |
| COVERAGE | ✅ | n/a, see sensors |
| NO EXTRAS | ✅ | Nothing outside the spec; added facts have Inventory rows |

The old README was read in full against the new documents. No statement was found lost. The restructure is cohesive: each role has a clear path, the pages are short and headed, and the old walls of text are gone.

### Stated deviations

| Deviation | Judgement |
|---|---|
| Inventory rows C9 and A13 added; A12 extended with `CLAUDE_CODE_PLUGIN_CACHE_DIR` | Fine; the variable is read in `internal/claudecfg/paths.go` |
| Two pronouns made explicit in `security.md` | Fine, meaning unchanged |
| Lone-broker quickstart mentions `agent-bus doctor` | Fine, agrees with the installer's "Next steps" |
| Comma fix in `CLAUDE.md` (2c80896) | Fine |
| `plugin validate` advisory: README has no marketplace install line | Does not matter: the plugin is an alternative, which the README links instead of including, and `guide/claude-code.md` has both forms. The missing link is E3 |

## Findings

- **E1** (PATTERNS), `docs/hermes.md:120`: "Either way the gateway must be told" now comes before the two cases it refers to, which moved into sub-bullets below it.
- **E2** (PATTERNS), `docs/guide/account.md:45`: "Next, configure Claude Code" sits before the page's last section, "Use the account on another computer".
- **E3** (BEHAVIOUR), `README.md:54`, `README.md:70-86`: Analyst says a quickstart step with alternatives or options links to the docs. The `agent-bus setup` steps have no link to the plugin or manual way, and the install steps none to the install options. Only the Documentation table leads there.
- **E4** (PATTERNS), `docs/operator/hostmaster.md:43`: "The hostmaster cannot be removed." The source and `security.md` say "cannot be removed through the API". The qualifier is dropped, which strengthens a security statement.
- **E5** (PATTERNS), `docs/security.md:41`: "every step that trusts a key by hand, replaces a credential or takes something away, also ask for a typed `yes`". `claim` with a recovery code replaces the old hostmaster and ends its sessions; on a computer that already pins the broker and holds no credential it asks only for the code (`internal/enroll/enroll.go`, `register`). The sentence overstates the guarantee. This is the wording of correction C1, so C1 needs the same fix.
- **E6** (BEHAVIOUR), `docs/guide/teamwork.md:28`, `docs/hermes.md:116`: both describe a human trust step (giving agents peers' names; pre-authorising approvals) without pointing to `concepts.md#trust-is-a-human-decision` (Analyst "Trust steps", D3).
- **E7** (BEHAVIOUR), `docs/operator/broker.md:43-49`: the broker owner is sent to run `claim` on their own machine and then to the hostmaster page, but neither page says to install the binary there or to configure Claude Code, which the admin tools need. The only route is a "Next" line further down an anchored section of another page.

## Triage

| ID | Criterion | Finding | Decision |
|----|-----------|---------|----------|
| E1 | PATTERNS | Dangling "Either way" | fix |
| E2 | PATTERNS | "Next" line before the last section | fix |
| E3 | BEHAVIOUR | Quickstart alternatives not linked | fix |
| E4 | PATTERNS | "through the API" dropped | fix |
| E5 | PATTERNS | Typed-`yes` guarantee overstated | fix: the code decides |
| E6 | BEHAVIOUR | Trust steps without the link | fix |
| E7 | BEHAVIOUR | Broker owner path lacks install and configure | fix |

## Chosen for fix round

Round 1: E1, E2, E3, E4, E5, E6, E7. After the fixes, run `go test ./internal/scripttest` and `docs_check.py`.

## Second pass: 7d2e430

> A new fresh-context evaluation after fix round 1. The evaluator reviewed the fix itself; no separate reviewer agent was started.
> The sections above record the first pass at 8662099. The verdict below is the current one.

### Sensors

| Check | Result |
|-------|--------|
| `go vet ./...` and `GOOS=windows go vet ./...` | ✅ clean |
| `gofmt -l .` | ✅ clean |
| `just test` (`-race -cover`) | ✅ all packages pass, `internal/scripttest` included |
| `docs_check.py` | ✅ the same two intended literals, no paragraph over 110 words |
| Paragraphs over 80 words, table cells over 45 | ✅ none |
| `claude plugin validate .` | ✅ passes, with the same advisory |
| `origin/main` against the baseline | ✅ unmoved |
| Privacy and attribution | ✅ nothing found |
| Windows and macOS CI | not run: the branch is not pushed |

### Fixes

| ID | Result |
|----|--------|
| E1 | ✅ "Either way" follows the two cases it refers to |
| E2 | ✅ The "Next" line ends the page |
| E3 | ✅ Both quickstarts link the install options and the plugin or manual way; the links resolve |
| E4 | ✅ "through the API" restored, as in the old README and `internal/broker/accounts.go` |
| E5 | ✅ The list of typed-`yes` steps matches every `confirm` call in `internal/enroll`; the `claim` recovery statement matches `register` and `pinFlow`; Inventory C1 agrees |
| E6 | ✅ Both places link `concepts.md#trust-is-a-human-decision` |
| E7 | ✅ The broker owner is told to install, claim and configure, and the hostmaster page says where the admin tools come from |

All seven criteria are ✅ (COVERAGE: n/a). No new finding.

One note, not counted as a finding: in `docs/security.md:52`, "This is a speed bump" now follows the typed-`yes` list instead of the terminal sentence. The same sentence names the terminal, and the claim holds under either reading.

## Verdict

- [x] **PASS**: all criteria ✅, ready to archive
- [ ] **PARTIAL PASS**: only ⚠️ warnings
- [ ] **FAIL**: one or more ❌
