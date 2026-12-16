// Package query converts public list API parameters into typed filter,
// projection, include, sort, count, and pagination plans.
//
// Query parsing is a security boundary: public field names are accepted only
// through resolvers supplied by metadata or generated code. The package also
// enforces query complexity limits before repository SQL is built.
package query
