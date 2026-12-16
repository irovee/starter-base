package usecase

// ResultStatusOK is the transport-neutral success status used by use cases
// that persist idempotency replay metadata.
//
// Use cases must not import net/http only to access status constants. HTTP
// handlers remain responsible for translating operation results to transport
// responses.
const ResultStatusOK = 200

// ResultStatusCreated is the transport-neutral created status used by use
// cases that persist synchronous creation replay metadata.
const ResultStatusCreated = 201

// ResultStatusAccepted is the transport-neutral accepted status used by use
// cases that persist asynchronous command replay metadata.
const ResultStatusAccepted = 202
