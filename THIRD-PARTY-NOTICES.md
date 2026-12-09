# Third-party notices: draqen-api

Audited on Dec 5, 2026 at commit 473e66c9 (`main`) with `go list -deps ./...` (compiled packages), `go list -deps -test ./...` (test builds) and `go list -m all` (module graph); every licence file below was read from the downloaded module source. Each component stays under its own licence; the Draqen Commercial Licence (see LICENSE) does not apply to them. The Go standard library and toolchain (BSD-3-Clause, Copyright 2009 The Go Authors) are also part of every binary.

This file is an inventory. It does not replace the licence and permission texts (and NOTICE files) that must accompany any distribution of a binary; release packaging must generate and ship a full licence-text bundle (see the release-packaging item in draqen-docs `TODO.md`).

## Modules compiled into the binaries (direct and indirect)

| Module | Version | Licence | Copyright | Direct |
|---|---|---|---|---|
| github.com/aws/aws-sdk-go-v2 | v1.49.1 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | yes |
| github.com/aws/aws-sdk-go-v2/config | v1.33.26 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | yes |
| github.com/aws/aws-sdk-go-v2/credentials | v1.21.7 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | no |
| github.com/aws/aws-sdk-go-v2/feature/ec2/imds | v1.20.12 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | no |
| github.com/aws/aws-sdk-go-v2/internal/configsources | v1.5.16 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | no |
| github.com/aws/aws-sdk-go-v2/internal/endpoints/v2 | v2.8.16 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | no |
| github.com/aws/aws-sdk-go-v2/internal/v4a | v1.5.15 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | no |
| github.com/aws/aws-sdk-go-v2/service/internal/accept-encoding | v1.13.27 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | no |
| github.com/aws/aws-sdk-go-v2/service/internal/presigned-url | v1.14.15 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | no |
| github.com/aws/aws-sdk-go-v2/service/bedrockruntime | v1.64.4 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | yes |
| github.com/aws/aws-sdk-go-v2/service/signin | v1.14.3 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | no |
| github.com/aws/aws-sdk-go-v2/service/sqs | v1.53.3 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | yes |
| github.com/aws/aws-sdk-go-v2/service/ssm | v1.84.3 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | yes |
| github.com/aws/aws-sdk-go-v2/service/sso | v1.39.8 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | no |
| github.com/aws/aws-sdk-go-v2/service/translate | v1.43.13 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | yes |
| github.com/aws/aws-sdk-go-v2/service/ssooidc | v1.44.8 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | no |
| github.com/aws/aws-sdk-go-v2/service/sts | v1.54.0 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | no |
| github.com/aws/smithy-go | v1.29.0 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates (NOTICE below) | yes |
| github.com/cespare/xxhash/v2 | v2.3.0 | MIT | Copyright (c) 2016 Caleb Spare | no |
| github.com/google/uuid | v1.6.0 | BSD-3-Clause | Copyright (c) 2009,2014 Google Inc. | yes |
| github.com/jackc/pgpassfile | v1.0.0 | MIT | Copyright (c) 2019 Jack Christensen | no |
| github.com/jackc/pgservicefile | v0.0.0-20240606120523-5a60cdf6a761 | MIT | Copyright (c) 2020 Jack Christensen | no |
| github.com/jackc/pgx/v5 | v5.13.0 | MIT | Copyright (c) 2013-2021 Jack Christensen | yes |
| github.com/jackc/puddle/v2 | v2.2.3 | MIT | Copyright (c) 2018 Jack Christensen | no |
| github.com/santhosh-tekuri/jsonschema/v6 | v6.0.3 | Apache-2.0 | see the module LICENSE (no NOTICE file) | yes |
| go.opentelemetry.io/otel | v1.47.0 | Apache-2.0 | The OpenTelemetry Authors | yes |
| go.opentelemetry.io/otel/trace | v1.47.0 | Apache-2.0 | The OpenTelemetry Authors | yes |
| golang.org/x/sync | v0.22.0 | BSD-3-Clause | Copyright 2009 The Go Authors | no |
| golang.org/x/text | v0.41.0 | BSD-3-Clause | Copyright 2009 The Go Authors | yes |
| gopkg.in/yaml.v3 | v3.0.1 | MIT and Apache-2.0 (per file; see its LICENSE and NOTICE) | Copyright (c) 2006-2011 Kirill Simonov; 2011-2019 Canonical Ltd. (LICENSE); NOTICE: 2011-2016 Canonical Ltd. | yes |

## Other modules in the module graph (`go list -m all`; not compiled into any binary, including test builds)

| Module | Version | Licence |
|---|---|---|
| github.com/creack/pty | v1.1.9 | MIT (text read; no SPDX header in the file) |
| github.com/davecgh/go-spew | v1.1.1 | ISC |
| github.com/dlclark/regexp2 | v1.11.0 | MIT |
| github.com/go-logr/logr | v1.4.4 | Apache-2.0 |
| github.com/go-logr/stdr | v1.2.2 | Apache-2.0 |
| github.com/google/go-cmp | v0.7.0 | BSD-3-Clause |
| github.com/kr/pretty | v0.3.0 | MIT |
| github.com/kr/text | v0.2.0 | MIT |
| github.com/pmezard/go-difflib | v1.0.0 | BSD-3-Clause |
| github.com/rogpeppe/go-internal | v1.16.0 | BSD-3-Clause |
| github.com/stretchr/objx | v0.1.0 | MIT |
| github.com/stretchr/testify | v1.12.1 | MIT |
| go.opentelemetry.io/auto/sdk | v1.2.1 | Apache-2.0 |
| go.opentelemetry.io/otel/log, metric | v1.47.0 | Apache-2.0 |
| go.yaml.in/yaml/v3 | v3.0.5 | MIT and Apache-2.0 (per file) |
| golang.org/x/mod, x/sys, x/tools | v0.38.0, v0.26.0, v0.48.0 | BSD-3-Clause |
| gopkg.in/check.v1 | v1.0.0-20201130134442-10cb98267c6c | BSD-2-Clause |

No copyleft, network-copyleft or unknown licence was found. The graph is pruned: `go list -m all` lists only modules named by go.mod files; the compiled set above is the authoritative one.

## Attributions required when distributing binaries

- MIT and ISC: reproduce the copyright and permission notice (this file serves that purpose together with the module LICENSE files).
- BSD-3-Clause and BSD-2-Clause: reproduce the copyright notice, conditions and disclaimer in the documentation or other materials supplied with a binary distribution; the names of the authors may not be used to endorse the product.
- Apache-2.0 (OpenTelemetry, jsonschema): include a copy of the licence; keep any NOTICE file content (none shipped by these modules); state significant changes if the source is modified.
- gopkg.in/yaml.v3: include the MIT text and the Apache-2.0 text for the files under each (module LICENSE) plus its NOTICE (Copyright 2011-2016 Canonical Ltd.).

## AWS SDK for Go v2 (added by F00-U24, `internal/platform/adapters/awssdk`)

Added to go.mod by F00-U24 (the 16 modules above, audited with `go list -deps ./cmd/...` on Dec 5, 2026). Earlier plan text: adapters for SQS, SSM and similar services (F00-U15). A probe module (scratch, not committed) importing `aws`, `config`, `service/sqs`, `service/ssm`, `service/secretsmanager`, `service/s3` and `service/scheduler` resolved the following; all LICENSE files were read from the downloaded sources.

| Module | Version (probe) | Licence |
|---|---|---|
| github.com/aws/aws-sdk-go-v2 and every `github.com/aws/aws-sdk-go-v2/...` module in the probe (config, credentials, feature/ec2/imds, internal/*, service/*) | v1.49.0 (core); service and internal modules between v1.5.15 and v1.117.1 | Apache-2.0 (LICENSE.txt identical in every module checked) |
| github.com/aws/smithy-go | v1.28.11 | Apache-2.0 |

The probe pulled in no non-AWS third-party module. Notices to carry:

- `NOTICE.txt` of aws-sdk-go-v2: "AWS SDK for Go. Copyright 2015 Amazon.com, Inc. or its affiliates. All Rights Reserved. Copyright 2014-2015 Stripe, Inc."
- `NOTICE` of smithy-go: "Copyright Amazon.com, Inc. or its affiliates. All Rights Reserved."
- Embedded third-party code under BSD-3-Clause ("Copyright (c) 2009 The Go Authors"): `internal/sync/singleflight/LICENSE` in both aws-sdk-go-v2 and smithy-go, and `transport/http/protocol/internal/json/internal/stdlib/LICENSE` in smithy-go. Reproduce these notices when binaries are distributed.
- Apache-2.0 requires the licence text and NOTICE content to accompany a redistribution.

Re-run this check against the real go.sum when the dependency is added. Other AWS service modules not in the probe: UNVERIFIED (expected to carry the same LICENSE, not read).

### S3 (added by F00-U115, `internal/platform/adapters/awssdk/s3*.go`)

Added to go.mod by F00-U115: `service/s3` v1.117.1 (direct) and three indirect modules it needs. The LICENSE.txt of each was read from the downloaded module cache on Dec 8, 2026; all four are the Apache-2.0 text, byte-identical (same SHA-256) to the LICENSE.txt of `aws-sdk-go-v2` v1.49.0. None ships a NOTICE file, and no non-AWS module came with them (go.sum grew by these four modules only).

| Module | Version | Licence |
|---|---|---|
| github.com/aws/aws-sdk-go-v2/service/s3 | v1.117.1 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/service/internal/s3shared | v1.20.15 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/service/internal/checksum | v1.11.16 | Apache-2.0 |
| github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream | v1.7.29 | Apache-2.0 |

The notices to carry are the ones listed above for the SDK core and smithy-go (unchanged). The s3 version equals the probe version, so the "UNVERIFIED" remark above no longer applies to `service/s3`.

## OpenAPI contract harness (added by F00-U27, `internal/platform/testkit/conformance`)

Added to go.mod by F00-U27. The four modules below are imported by the conformance package, which only test code uses: `go list -deps ./cmd/...` lists none of them, so they are in no shipped binary, but they are in test builds. Every licence file was read from the downloaded module source (Go module cache) on Dec 5, 2026.

| Module | Version | Licence | Copyright | Direct |
|---|---|---|---|---|
| github.com/getkin/kin-openapi | v0.153.0 | MIT | Copyright (c) 2017-2018 the project authors | yes |
| github.com/go-openapi/jsonpointer | v0.22.5 | Apache-2.0 (NOTICE below) | Copyright 2015-2025 go-swagger maintainers | no |
| github.com/go-openapi/swag/jsonname | v0.25.5 | Apache-2.0 (no NOTICE file) | Copyright 2015-2025 go-swagger maintainers (SPDX header) | no |
| go.yaml.in/yaml/v4 | v4.0.0 | Apache-2.0 for most files; the libyaml port under `internal/libyaml` is MIT (NOTICE below) | Copyright 2011-2019 Canonical Ltd; 2025 The go-yaml Project Contributors; 2006-2010 Kirill Simonov (libyaml files) | no |

Notices to carry if a binary ever includes them:

- `NOTICE` of go-openapi/jsonpointer: "Copyright 2015-2025 go-swagger maintainers"; the software derives from sigu-399/jsonpointer (Copyright 2013 sigu-399), which the NOTICE recalls.
- `NOTICE` of go.yaml.in/yaml/v4: the libyaml-derived files are MIT (Copyright 2006-2010 Kirill Simonov); the remaining files are Apache-2.0 (Copyright 2011-2019 Canonical Ltd, 2025 The go-yaml Project Contributors).

Module graph only (named by go.mod files of the new modules, not compiled anywhere): github.com/gorilla/mux v1.8.0 (BSD-3-Clause, Copyright (c) 2012-2018 The Gorilla Authors; kin-openapi's gorillamux router, which this repository does not import) and github.com/go-openapi/testify/v2 v2.4.0 (Apache-2.0). No copyleft, network-copyleft or unknown licence was found among the six. `github.com/kr/text` left the indirect block of go.mod when `go mod tidy` ran (still in the module graph, MIT).

## Rich-text Markdown round-trip test (added by F05-U02 follow-up, `internal/richtext`)

| Module | Version | Licence | Copyright | Direct |
|---|---|---|---|---|
| github.com/yuin/goldmark | v1.8.7 | MIT | Copyright (c) 2019 Yusuke Inuzuka | yes |

Imported only by `_test.go` files of `internal/richtext` (a CommonMark and GFM parser that reads the serialised Markdown back), so it is in no shipped binary: `go list -deps ./cmd/...` does not list it. The LICENSE file was read from the downloaded module source on Dec 8, 2026. The module has no dependencies of its own.

## CDK app (added by F27-I01, `deploy/cdk`; npm, pinned in `deploy/cdk/package-lock.json`)

Direct dependencies. `aws-cdk-lib`, `constructs` and `zod` are used by the app at synth time; the rest are build and test tooling only and are not part of any binary. Licences read from the installed packages.

| Package | Version | Licence | Use |
|---|---|---|---|
| aws-cdk-lib | 2.278.0 | Apache-2.0 (NOTICE ships in the package) | constructs library |
| constructs | 10.8.1 | Apache-2.0 | construct base |
| zod | 4.6.7 | MIT | config schema validation |
| aws-cdk | 2.1149.0 | Apache-2.0 | CLI (`cdk synth`), dev |
| typescript | 5.9.3 | Apache-2.0 | dev |
| ts-node | 10.9.2 | MIT | runs `bin/draqen.ts`, dev |
| jest, ts-jest, @types/jest, @types/node | 30.5.2, 29.4.15, 30.0.0, 22.20.7 | MIT | tests, dev |

Transitive tree (313 packages, dev and bundled): MIT, ISC, Apache-2.0, BSD-2/3-Clause, BlueOak-1.0.0, `(MIT OR CC0-1.0)`; two need a note: `case` 1.6.3 (bundled in aws-cdk-lib) is `MIT OR GPL-3.0-or-later` and is used under MIT; `caniuse-lite` (CC-BY-4.0 data, dev only via the Jest toolchain) is not distributed. No GPL-only, AGPL or SSPL package.

## Added by F24-07 and F24-08
`service/translate` v1.43.13 and `service/bedrockruntime` v1.64.4 (both direct, Apache-2.0, LICENSE.txt byte-identical to the one of `aws-sdk-go-v2`, read from the module cache on Dec 9, 2026) for the Amazon Translate and Bedrock adapters under `internal/translation/providers/`. Adding them raised `aws-sdk-go-v2` to v1.49.1, `smithy-go` to v1.29.0, `aws/protocol/eventstream` to v1.7.30 and `internal/configsources` and `internal/endpoints/v2` to v1.5.16 and v2.8.16 (same licence and NOTICE as before). The Google adapter uses plain HTTPS and adds no module.
