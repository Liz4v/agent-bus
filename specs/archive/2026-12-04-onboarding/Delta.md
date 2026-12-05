# Delta: Onboarding (P3 + P4)

> Specification delta: what changes relative to the current system.

## ADDED

- `agent-bus admin list|approve|reject|remove|max|invite`: human-only, terminal-gated hostmaster commands that use the broker file's pin and credential. `reject` and `remove` ask for typed `yes`.
- `agent-bus invite --broker URL [--name NAME]` prints a `register` command line that carries the pinned fingerprint. It needs no terminal and makes no network call.
- Pre-approved invites. The hostmaster creates one with `agent-bus admin invite NAME`, in a terminal and for the hostmaster only. It is bound to that name, works once, and expires after 24 hours; the broker stores only a hash of its code. `register --invite CODE` with the matching name makes the account active at once, or pending if the active cap is full. While an invite is outstanding, the name is reserved. `admin list` and `admin_list_accounts` show outstanding invites without their codes. `admin reject NAME` cancels an unused invite.
- `--fingerprint SHA256:…` on `register` and `pin`. They pin only on an exact match and refuse a mismatch without prompting.

## MODIFIED

- **Registration when active accounts are at the cap:**
  - **Before:** it is refused with the uniform `registration_refused`, and the hostmaster isn't notified.
  - **After:** it is queued as pending, and `registration_pending` goes to subscribed hostmaster sessions.
- **Pending limit:** 5 → 20.
- **Pending expiry:** 2 hours → 24 hours.
- **The README's uniform-refusal statement:**
  - **Before:** "A name that is taken, a full broker and an invalid request all give the same refused answer."
  - **After:** a full broker no longer refuses. The refusal still doesn't say why (a taken name, an invalid name, too many pending requests, a wrong claim code).
- **The client's refusal text on `register`:**
  - **Before:** "the name may be taken or the broker may be full".
  - **After:** wording that is true for both old and new brokers and doesn't claim fullness as the cause.
- **The trust-on-first-use prompt in `register`, `claim` and `pin`:** it still asks you to compare the fingerprint with `sudo agent-bus broker fingerprint`. In `register` and `pin` it now also mentions asking the hostmaster for an invite command that carries the fingerprint (not in `claim`, whose user is the hostmaster; critic round 3).
- **Hostmaster skill, admin tool texts and README limits:** "at most 5 pending" and "expires after 2 hours" become 20 and 24 hours. The hostmaster skill notes that a request can arrive while the broker is full, and that approval needs the cap raised first. It also mentions the terminal alternative (`agent-bus admin …`), which is for the human only.
- **Security model:** the flood-protection sentence now states the pending cap of 20 and the 24-hour expiry. The trust-on-first-use paragraph describes the `--fingerprint` exact-match route.
- **Register request:** it gains an optional invite code. The uniform refusal now also covers a wrong, expired or used invite code, and a name reserved by an invite.
- **Security model:** it covers invite codes: a code is a bearer secret for one account, kept only as a hash, can sit in shell history until used, and works once within 24 hours.

## REMOVED

- The active-account cap check at registration time. The cap still applies at approval.
