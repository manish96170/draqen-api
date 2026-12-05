// Package awssdk maps the process ports of the platform kit (bootstrap.SSMAPI, queue.SQSAPI) to the AWS SDK for Go v2. It is the only
// package of the repository that imports the SDK; core packages keep their own ports and tests use fakes (F00-U24).
//
// Each adapter takes a thin interface of the one SDK call it needs, so a test passes a fake and no test reaches AWS. The clients are created
// lazily (Lazy*), because loading the default config must not cost the cold start of a function that never reads an SSM reference.
package awssdk
