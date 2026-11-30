# University feedback staff scope

The November 30 identity and security audits found that recipient grants could survive a staff transfer and still authorize access to complaints at the former university. Feedback now checks the current staff binding and explicit recipient assignment for inbox entries, recipient lists, complaint threads, photos, replies, status changes and routine notification selection.

The migration removes existing grants for deleted accounts, ineligible roles and mismatched university bindings. A binding change or revocation retires the appointment's grants in the same transaction. The general admin role editor also retires grants on a transition to or from a staff or administrator role. Reaffirming a binding at the same university preserves valid grants. Recipient assignment and staff feedback writes lock the account before checking its current scope so they serialize with the supported appointment changes.

Platform administrators retain access to non-held complaints across universities and to attachments during moderation. Routine dispatch requires an explicit recipient assignment. Recipients with no eligible assignees are unavailable for new student filings.

## Verification

- The feedback, B2B and admin package suites passed on local PostgreSQL with `go test -count=1 -v ./internal/feedback ./internal/b2b ./internal/admin`.
- `TestStaffTransferAndReappointment` uses two synthetic universities in local PostgreSQL. It checks inbox rows, signed thread access, JPEG access, rejected and successful replies and status changes, ordinary and SLA notification recipients, same-university reappointment after both revocation paths, transfer back to the original university and staff self-deletion. It captures notifications in memory.
- A separate PostgreSQL migration check populated the previous schema with valid staff and administrator grants, mismatched and unbound staff, a former staff member and a deleted administrator. The migration retained the two valid grants, and self-deletion through `app_user` cascaded successfully.

## Limits

Legacy assignment rows have no creation timestamp. If a staff member left and returned to the same university before this migration, an earlier grant can be indistinguishable from a current one. The notification scope check applies at recipient selection. Previously accepted notifications follow the existing delivery queue.
