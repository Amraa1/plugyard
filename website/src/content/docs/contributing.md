---
title: Contribute to Plugyard
description: Build and test Plugyard locally, preview website documentation, and open a pull request.
---

Use the [GitHub issue tracker](https://github.com/Amraa1/plugyard/issues) to report problems or discuss changes. For a simulation problem, include `plugyard info`, the OCPP version, steps to reproduce, and a relevant excerpt from the charger log. Remove CSMS credentials and API tokens before sharing files or logs.

## Build and test Plugyard

Clone the repository or your fork. Use the Go version specified in [go.mod](https://github.com/Amraa1/plugyard/blob/main/go.mod).

```sh
git clone https://github.com/Amraa1/plugyard.git
cd plugyard
go build .
go vet ./...
go test ./...
```

Run `gofmt` on Go files you edit. CI runs the Go checks on Linux, macOS, and Windows. For simulator behavior and terminology, see the [specification](https://github.com/Amraa1/plugyard/blob/main/docs/SPEC.md) and [project glossary](https://github.com/Amraa1/plugyard/blob/main/CONTEXT.md).

## Edit and preview the docs

The website uses Astro and Starlight. Pages live in `website/src/content/docs/`, and the navigation lives in `website/astro.config.mjs`. From the repository root, use Node.js 24 or later:

```sh
cd website
npm ci
npm run dev
```

Open the URL printed by Astro with the `/plugyard/` base path. Run `npm run check` and `npm run build` before submitting. Keep existing guide URLs stable and try changed CLI or Docker examples with the release the docs describe. [Documentation release policy](https://github.com/Amraa1/plugyard/blob/main/docs/adr/0015-publish-release-based-documentation-at-stable-urls.md)

## Open a pull request

Describe the problem, the change, and how you verified it. Link the issue if there is one. For user-facing behavior changes, update the relevant guide and mention which OCPP versions you checked.
