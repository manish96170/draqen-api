# Third-party notices: draqen-api

Each component stays under its own licence; the Draqen Commercial Licence (see LICENSE) does not apply to them. Full licence texts are in each module's LICENSE file (Go module cache, or the vendored copy if you vendor). Audited with `go list -deps -test ./...` on Nov 24, 2026.

## Modules compiled into the binary (direct and indirect)

| Module | Version | Licence | Copyright |
|---|---|---|---|
| github.com/aws/aws-sdk-go-v2 | v1.49.0 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates |
| github.com/aws/aws-sdk-go-v2/config | v1.33.26 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates |
| github.com/aws/aws-sdk-go-v2/credentials | v1.21.7 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates |
| github.com/aws/aws-sdk-go-v2/feature/ec2/imds | v1.20.12 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates |
| github.com/aws/aws-sdk-go-v2/internal/configsources | v1.5.15 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates |
| github.com/aws/aws-sdk-go-v2/internal/endpoints/v2 | v2.8.15 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates |
| github.com/aws/aws-sdk-go-v2/internal/v4a | v1.5.15 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates |
| github.com/aws/aws-sdk-go-v2/service/internal/accept-encoding | v1.13.27 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates |
| github.com/aws/aws-sdk-go-v2/service/internal/presigned-url | v1.14.15 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates |
| github.com/aws/aws-sdk-go-v2/service/signin | v1.14.3 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates |
| github.com/aws/aws-sdk-go-v2/service/sqs | v1.53.3 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates |
| github.com/aws/aws-sdk-go-v2/service/ssm | v1.84.3 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates |
| github.com/aws/aws-sdk-go-v2/service/sso | v1.39.8 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates |
| github.com/aws/aws-sdk-go-v2/service/ssooidc | v1.44.8 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates |
| github.com/aws/aws-sdk-go-v2/service/sts | v1.54.0 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates |
| github.com/aws/smithy-go | v1.28.11 | Apache-2.0 | Copyright Amazon.com, Inc. or its affiliates |
| github.com/cespare/xxhash/v2 | v2.3.0 | MIT | Copyright (c) 2016 Caleb Spare |
| github.com/google/uuid | v1.6.0 | BSD-3-Clause | Copyright (c) 2009,2014 Google Inc. |
| github.com/jackc/pgpassfile | v1.0.0 | MIT | Copyright (c) 2019 Jack Christensen |
| github.com/jackc/pgservicefile | v0.0.0-20240606120523-5a60cdf6a761 | MIT | Copyright (c) 2020 Jack Christensen |
| github.com/jackc/pgx/v5 | v5.13.0 | MIT | Copyright (c) 2013-2021 Jack Christensen |
| go.opentelemetry.io/otel | v1.47.0 | Apache-2.0 | The OpenTelemetry Authors |
| golang.org/x/text | v0.41.0 | BSD-3-Clause | Copyright 2009 The Go Authors |

## Other modules in the module graph (`go list -m all`; test, tooling or graph-only, not in the binary)

| Module | Version | Licence |
|---|---|---|
| github.com/davecgh/go-spew | v1.1.1 | ISC |
| github.com/go-logr/logr | v1.4.4 | Apache-2.0 |
| github.com/go-logr/stdr | v1.2.2 | Apache-2.0 |
| github.com/google/go-cmp | v0.7.0 | BSD-3-Clause |
| github.com/jackc/puddle/v2 | v2.2.3 | MIT |
| github.com/kr/pretty | v0.3.0 | MIT |
| github.com/pmezard/go-difflib | v1.0.0 | BSD-3-Clause |
| github.com/stretchr/objx | v0.1.0 | MIT |
| github.com/stretchr/testify | v1.12.1 | MIT |
| go.opentelemetry.io/auto/sdk | v1.2.1 | Apache-2.0 |
| go.opentelemetry.io/otel/log, metric, trace | v1.47.0 | Apache-2.0 |
| go.yaml.in/yaml/v3 | v3.0.5 | MIT and Apache-2.0 |
| golang.org/x/mod, x/sync, x/tools | v0.38.0, v0.22.0, v0.48.0 | BSD-3-Clause |
| gopkg.in/check.v1 | v1.0.0-20201130134442-10cb98267c6c | BSD-2-Clause |
| gopkg.in/yaml.v3 | v3.0.1 | MIT and Apache-2.0 |

Licences of the modules not in the binary were read from the licence files where the module was in the local cache and otherwise taken from the upstream repository; re-verify before release.

AWS SDK for Go v2 (added by F00-U24 for the SSM and SQS adapters in `internal/platform/adapters/awssdk`): Apache-2.0; the NOTICE of `aws-sdk-go-v2` reads "AWS SDK for Go. Copyright 2015 Amazon.com, Inc. or its affiliates. All Rights Reserved. Copyright 2014-2015 Stripe, Inc." and that of `smithy-go` "Copyright Amazon.com, Inc. or its affiliates. All Rights Reserved."; both are reproduced here as the licence requires. Audited with `go list -deps ./cmd/...` on Dec 5, 2026.

Apache-2.0 components (OpenTelemetry): licensed under the Apache License 2.0, http://www.apache.org/licenses/LICENSE-2.0 . BSD-3-Clause components: redistribution in binary form must reproduce the copyright notice and the licence conditions in the documentation; this file serves that purpose. MIT components: the copyright notice and permission notice above apply.
