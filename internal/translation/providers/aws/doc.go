// Package aws is the Amazon Translate adapter: one TranslateText call per segment with bounded concurrency, custom
// terminologies as native glossaries, credentials from the SDK chain of the aws.Config the caller passes in
// (instance role or an assumed role). The package never reads the environment.
package aws
