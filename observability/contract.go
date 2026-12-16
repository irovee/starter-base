package observability

const (
	MetricDBTransactionsTotal      = "db_transactions_total"
	MetricDBTransactionDuration    = "db_transaction_duration"
	MetricRepositoryOperations     = "repository_operations_total"
	MetricRepositoryOperationTime  = "repository_operation_duration"
	MetricHTTPRequests             = "http_requests_total"
	MetricHTTPRequestDuration      = "http_request_duration"
	MetricHTTPResourceOperations   = "http_resource_operations_total"
	MetricHTTPResourceOperationDur = "http_resource_operation_duration"
	MetricEventDeliveries          = "event_deliveries_total"
	MetricEventInboxDuplicates     = "event_inbox_duplicates_total"
	MetricEventInboxRejections     = "event_inbox_rejections_total"
	MetricEventQueueRetries        = "event_queue_retries_total"
	MetricEventDeadLetters         = "event_dead_letters_total"
	MetricEventOldestAge           = "event_oldest_age"
)

const (
	FieldRequestID     = "rid"
	FieldOperation     = "op"
	FieldOutcome       = "outcome"
	FieldRetries       = "retries"
	FieldDuration      = "duration"
	FieldMethod        = "method"
	FieldPath          = "path"
	FieldStatus        = "status"
	FieldModel         = "model"
	FieldModule        = "module"
	FieldQueueFamily   = "queue_family"
	FieldConsumerGroup = "consumer_group"
	FieldEventType     = "event_type"
	FieldVersion       = "version"
	FieldStage         = "stage"
)

// RequiredEventFields are bounded operational dimensions. Tenant, actor,
// event, request and correlation identifiers must never be metric labels.
func RequiredEventFields() []string {
	return []string{FieldModule, FieldQueueFamily, FieldConsumerGroup, FieldEventType, FieldVersion, FieldOutcome}
}

func RequiredRepositoryFields() []string {
	return []string{FieldOperation, FieldDuration, FieldModel}
}

func RequiredHTTPFields() []string {
	return []string{FieldRequestID, FieldMethod, FieldPath, FieldStatus, FieldDuration}
}

func RequiredDBTransactionFields() []string {
	return []string{FieldOutcome, FieldRetries, FieldDuration}
}
