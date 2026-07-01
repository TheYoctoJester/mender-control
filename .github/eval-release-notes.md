## Evaluate Mender Control

Experimental and unsupported — provided "AS IS" with no warranty. See
the repository README.

**Requirements:** Docker with Compose v2, on a `linux/amd64` host.

```sh
tar xzf mender-control-eval-*.tar.gz
cd mender-control-eval
./run.sh --check     # preflight: docker, compose v2, port, disk, arch
./run.sh             # loads the bundled image and brings up the stack
```

Then open <http://localhost:8080> and sign in with the credentials
`run.sh` prints (also written to `state/admin-credentials.txt`). To try
it against a Mender Server, log in, go to **System → Mender bootstrap**,
and paste a Personal Access Token.

- `./run.sh --logs` — tail the container logs
- `./run.sh --stop` — stop the stack (data preserved)
- `./run.sh --wipe` — stop and remove all state

Verify the download with `sha256sum -c mender-control-eval.sha256`.
