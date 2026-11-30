# Platonus import and disconnect ordering

Platonus sign-in and account linking now store an opted-in connection in the same transaction as the verified identity. Both paths lock the SIVA user row before touching the encrypted connection. Disconnect takes the user lock first as well. This orders identity and connection writes together, so a disconnect removes the preceding import and a later reconnect keeps its own credentials and link generation.

The connection write uses a PostgreSQL savepoint. If storage fails, the verified identity can still commit and the response reports `platonusImport.status: error`. An unchecked import leaves any existing connection and its generation intact. A request with consent and an explicit import creates a new generation using migration 016. A routine provider refresh keeps its generation.

Provider authentication finishes before the identity transaction starts. Requests are ordered when they take the account lock. A request still authenticating with Platonus can take that lock after a disconnect. The initial sync callback runs only after successful storage and commit, outside the account lock. Disconnect and reconnect can finish while a previous request is still returning its response.

Local PostgreSQL tests hold the connection row while each import route reaches its write, then verify that disconnect waits for the import's user lock. They pause the original post-commit callback while disconnect and a new link finish, then verify that the newer identity and generation survive. A separate PostgreSQL constraint failure verifies that both sign-in and linking succeed when optional storage fails and that no initial sync starts for the failed write. The tests use a mocked provider.
