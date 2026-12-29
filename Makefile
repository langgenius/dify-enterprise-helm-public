CHART_DIR := charts/dify

.PHONY: test test-db test-redis test-vdb test-storage test-enterprise test-db-credentials test-external-secret test-all test-integration

# Run all tests
test: test-all

test-all:
	helm unittest $(CHART_DIR)

# Run individual test suites
test-db:
	helm unittest -f 'tests/db_test.yaml' $(CHART_DIR)

test-redis:
	helm unittest -f 'tests/redis_test.yaml' $(CHART_DIR)

test-vdb:
	helm unittest -f 'tests/vdb_test.yaml' $(CHART_DIR)

test-storage:
	helm unittest -f 'tests/storage_test.yaml' $(CHART_DIR)

test-enterprise:
	helm unittest -f 'tests/enterprise_test.yaml' $(CHART_DIR)

test-db-credentials:
	helm unittest -f 'tests/db_credentials_test.yaml' $(CHART_DIR)

test-external-secret:
	helm unittest -f 'tests/external_secret_test.yaml' $(CHART_DIR)

test-integration:
	cd test/integration && go test -timeout 30m ./...

# Update snapshots (when template output changes intentionally)
test-update:
	helm unittest -u $(CHART_DIR)

# Run tests with verbose output
test-verbose:
	helm unittest -d $(CHART_DIR)

# Lint the chart
lint:
	helm lint $(CHART_DIR)

# CI target: lint + test
ci: lint test

generate:
	helm-docs

