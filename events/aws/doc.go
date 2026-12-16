// Package aws adapts the base event contract to AWS SNS + SQS.
//
// Modules should not import this package directly from business logic. Select
// it in bootstrap/configuration and pass the resulting events.Provider through
// base-owned dependency surfaces.
package aws
