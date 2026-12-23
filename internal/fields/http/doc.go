// Package fieldshttp serves the field resolution reads of F06b: GET /v1/teams/{id}/create-config and GET /v1/issues/{id}/field-config.
//
// Both handlers are built and tested but not mounted (their operations stay in the designed fragment contract/fields.yaml): the per-field
// view and edit decisions need authz.FieldMatrix (F02, not merged; the Authorizer takes constant atoms only, so field.<key>.view cannot be asked
// per key from here) and the issue read needs the issues store and its visibility predicate (F04, not merged). Mounting without them would
// either fail open on closed fields or serve nothing.
package fieldshttp
