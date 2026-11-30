# Platonus sign-in consent and semester selection

## Connecting academic data

A student can use Platonus to sign in and verify their university identity. The server now requires the import feature, an explicit `"import": ["session"]` request and SIVA account consent before storing reusable encrypted credentials and invoking the initial academic sync.

Clearing the sign-in checkbox uses the submitted password for that login only. A previously connected account continues using its existing connection. The form explains where to disconnect it. A new account that selects import still goes through consent and then re-enters its password. The Settings connection form already sends the explicit import request.

## Switching semesters

The picker clears the previously displayed gradebook when another period is requested. It checks the returned academic year and semester before showing subjects, summary tiles or a cache timestamp. A failed request leaves the year and semester selected, shows the error and offers a retry. A successful cached response shows its fetch date and time. Selecting the current period restores the synced gradebook.

## Verification

- Go HTTP integration tests exercised the account routes with a temporary local PostgreSQL database and a fake Platonus TLS service. The checks cover a new account, returning sign-in with omitted, empty and unrecognized import values, explicit connection after consent, preservation of an existing link, initial-sync callback counts, disconnection and the storage-key precondition.
- The full Go auth package passed. All 41 tests in the gradebook, Platonus UI, Platonus view and English dictionary suites passed. ESLint passed for the two changed components and both browser specs.
- Three Chromium Playwright cases passed in the Kazakh 390 px project using a local Next development server with mocked API responses. The semester case exercised current → failed archive → cached retry → failed second archive → successful retry, a mismatched successful response, and return to the current term. The other cases checked the returning-user sign-in payload and visible completion message with the checkbox cleared and selected.

The investigation used local fixtures. Production records, university credentials, upstream availability and deployment were outside the verification scope.
