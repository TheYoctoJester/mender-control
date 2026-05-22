# Helm chart — pending

Reserved for the Mender Control Helm chart (slice 10 in the
roadmap). No chart files have been written yet — `make build`
does not produce a chart, and there is nothing to install from
this directory.

Until the chart lands, deploy via the container image built from
`deploy/docker/` and supply the configuration documented in
`.env.example` through whatever Kubernetes-native mechanism you
prefer (Secret + ConfigMap, an existing helper chart, etc.).

The design intent for the chart lives in
`docs/planning/02-architecture.md` and `docs/PROGRESS.md`
(slice-10 notes). When the chart is implemented, this file should
be replaced with the usual chart README.
