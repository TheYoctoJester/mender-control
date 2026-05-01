# Mender Server VCR recordings

This directory holds [`go-vcr`](https://github.com/dnaeon/go-vcr) cassettes
that capture HTTP exchanges with a real Mender Enterprise tenant. The tests
in `internal/mender/*_test.go` replay them by default (no network), so CI
runs deterministically and offline.

The pattern is documented in `docs/planning/09-conventions.md` §8.5.

## How to run the tests

Default — replay only, no network:

```sh
go test ./internal/mender/...
```

## How to refresh a cassette

Refreshing requires a Hosted Mender (or self-hosted Mender Enterprise) tenant
and a valid PAT. The PAT is read from the environment so it is never
written into the cassette. The `BeforeSaveHook` in `probe_test.go`
additionally strips the `Authorization` request header from every saved
interaction as defense-in-depth — even if a future change leaks the PAT
into the request, it will not land in the YAML.

1. Mint a short-lived PAT in the Mender UI (or via the management API).
2. Drop it into `.env.local` at the repo root (gitignored):

   ```sh
   MENDER_TEST_SERVER_URL=https://hosted.mender.io
   MENDER_TEST_PAT=eyJhbGc...   # the PAT plaintext
   ```

3. Re-record:

   ```sh
   set -a; source .env.local; set +a
   MENDER_RECORD=1 go test -count=1 -run TestProbe_Success ./internal/mender/
   MENDER_RECORD=1 go test -count=1 -run TestProbe_BadPAT  ./internal/mender/
   ```

4. Commit the updated YAML files. **Inspect them first** to confirm no
   secrets leaked. Run:

   ```sh
   grep -i 'authorization\|bearer.*ey[A-Za-z0-9]\{40,\}' internal/mender/recordings/*.yaml
   ```

   The match should be empty (or only show the server's WWW-Authenticate
   header on 401 responses, which is benign).

5. Revoke the test PAT in the Mender UI when you no longer need it.

## Cassette inventory

| Cassette                      | Endpoint                                       | Scenario                       |
|-------------------------------|------------------------------------------------|--------------------------------|
| `probe_success.yaml`          | `GET /api/management/v1/useradm/users/me`      | Valid PAT, 200 OK              |
| `probe_bad_pat.yaml`          | `GET /api/management/v1/useradm/users/me`      | Invalid PAT, 401               |
| `inventory_devices.yaml`      | `GET /api/management/v1/inventory/devices`     | First page of inventory; 200   |
| `releases.yaml`               | `GET /api/management/v1/deployments/deployments/releases` | First page of releases (per_page=200); 200 |

Add new entries to this table when you add new cassettes.
