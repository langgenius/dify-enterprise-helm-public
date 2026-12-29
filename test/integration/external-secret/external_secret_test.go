package externalsecret

import (
	"testing"

	utils "github.com/langgenius/dify-helm/test/integration/utils"
)

// TestExternalSecretParity proves that the Secrets produced when
// global.externalSecret.enabled=true (via external-secrets.io ExternalSecret
// CRs synced by the real operator) are byte-for-byte identical to the plain
// Secret objects the chart renders when global.externalSecret.enabled=false,
// for the same underlying values.
//
// It also asserts a representative set of individual fields declaratively
// (select a resource -> select a field -> assert value) against the SYNCED
// Secrets, which proves the ExternalSecret actually pulled the right keystore
// keys -- not merely that the two code paths happen to agree.
func TestExternalSecretParity(t *testing.T) {
	s := newSuite(t)
	secrets := DefaultSecrets()

	plain := s.RenderPlain(secrets)
	ext := s.RenderExternal(secrets)

	// 1. Completeness: every plain Secret must match its synced counterpart.
	utils.AssertSecretParity(t, plain, ext)

	// 2. Targeted, declarative field assertions against the synced namespace.
	name := func(suffix string) string { return fullname + "-" + suffix }

	ext.Secret(name("api-secret")).
		Field("SECRET_KEY").Equals(secrets.AppSecretKey).
		Field("CODE_EXECUTION_API_KEY").Equals(secrets.InnerApiKey).
		Field("GITHUB_CLIENT_ID").Equals(secrets.GithubClientID).
		Field("GITHUB_CLIENT_SECRET").Equals(secrets.GithubClientSecret).
		Field("GOOGLE_CLIENT_ID").Equals(secrets.GoogleClientID).
		Field("GOOGLE_CLIENT_SECRET").Equals(secrets.GoogleClientSecret).
		Field("NOTION_INTERNAL_SECRET").Equals(secrets.NotionInternalSecret).
		Field("NOTION_CLIENT_ID").Absent()

	ext.Secret(name("enterprise-secret")).
		Field("PASSWORD_ENCRYPTION_KEY").Equals(secrets.EnterprisePwEncKey).
		Field("DIFY_SECRET_KEY").Equals(secrets.AppSecretKey).
		Field("DASHBOARD_JWT_SECRET_KEY").Equals(secrets.EnterpriseAppSecretKey).
		Field("ENTERPRISE_SECRET_KEY_SALT").Equals(secrets.EnterpriseAdminSalt).
		Field("APP_RUNNER_CONTROL_SIGNING_KEY").Equals(secrets.AppRunnerSigningKey).
		Field("WEBAPP_PASSPORT_SIGNING_KEY").Equals(secrets.WebappPassportKey).
		Field("APP_RUNNER_OTLP_AUTH").Equals("Bearer " + secrets.InnerApiKey).
		Field("DIFY_DB_PASS").Equals(secrets.DBPassDify).
		Field("ENTERPRISE_DB_PASS").Equals(secrets.DBPassEnterprise)

	ext.Secret(name("plugin-connector-secret")).
		Field("ENTERPRISE_DB_PASS").Equals(secrets.DBPassEnterprise).
		Field("PLUGIN_DB_PASS").Equals(secrets.DBPassPluginDaemon).
		Field("S3_ACCESS_KEY").Equals(secrets.S3AccessKey).
		Field("S3_SECRET_KEY").Equals(secrets.S3SecretKey).
		Field("IMAGE_REPO_SECRET").Equals(secrets.ImageRepoSecret).
		Field("GITHUB_ACCESS_TOKEN").Equals(secrets.GithubAccessToken)

	// 3. Redis-derived envs. shared-redis-secret carries the raw password, but
	// celery/agent-backend/gateway/enterprise-collector each carry a composite
	// redis://...@host:port/db URL that only the chart (dify.redis.dsn helper,
	// plain path) or the keystore (Secrets.Keystore(), external path) can
	// produce -- there is no values.yaml field for it. AssertSecretParity above
	// already proves plain == ext for these; asserting both sides here against
	// an independently-computed expected value additionally proves each side
	// individually computes the *correct* URL (same host/port/password/db),
	// not just that they happen to agree.
	for _, ns := range []*utils.Namespace{plain, ext} {
		ns.Secret(name("shared-redis-secret")).
			Field("REDIS_PASSWORD").Equals(secrets.RedisPassword)
		ns.Secret(name("shared-celery-secret")).
			Field("CELERY_BROKER_URL").Equals(secrets.CeleryBrokerURL())
		ns.Secret(name("agent-backend-secret")).
			Field("DIFY_AGENT_REDIS_URL").Equals(secrets.AgentBackendRedisURL())
		ns.Secret(name("gateway-secret")).
			Field("REDIS_DSN").Equals(secrets.ExternalRedisDSN())
		ns.Secret(name("enterprise-collector-secret")).
			Field("REDIS_DSN").Equals(secrets.ExternalRedisDSN())
	}
}

// TestPluginConnectorNonS3Fallback covers the `else` branch in
// plugin-connector-secret(-ext).yaml that the main test never exercises
// (it uses persistence.type=s3). With persistence.type=local, S3_ACCESS_KEY
// must resolve to the literal string "dify-enterprise" in BOTH code paths.
func TestPluginConnectorNonS3Fallback(t *testing.T) {
	s := newSuite(t)
	secrets := DefaultSecrets()
	s.applyKeystore(secrets)

	const release = "dify-it-nons3"
	secretName := release + "-plugin-connector-secret"
	local := map[string]string{"persistence.type": "local"}

	plain := s.RenderPlainTemplate(release, "templates/plugin/plugin-connector-secret.yaml", secrets, local)
	ext := s.RenderExternalTemplate(release, "templates/plugin/plugin-connector-secret-ext.yaml", secretName, local)

	plain.Secret(secretName).Field("S3_ACCESS_KEY").Equals("dify-enterprise")
	ext.Secret(secretName).
		Field("S3_ACCESS_KEY").Equals("dify-enterprise").
		Field("S3_SECRET_KEY").Equals(secrets.InnerApiKey)
}

// TestStorageAzureBlobManagedIdentity covers the azure-blob managed-identity
// branch in storage-secret(-ext).yaml, which the main parity test never
// exercises (it uses persistence.type=s3). When
// persistence.azureBlob.useManagedIdentity=true, AZURE_BLOB_ACCOUNT_KEY must
// resolve to the constant "managedidentity" in BOTH code paths -- there is no
// keystore field for it: the plain Secret hardcodes the pre-base64'd
// bWFuYWdlZGlkZW50aXR5, while the ExternalSecret emits the literal
// "managedidentity" that ESO then base64-encodes to the same bytes.
func TestStorageAzureBlobManagedIdentity(t *testing.T) {
	s := newSuite(t)
	secrets := DefaultSecrets()
	s.applyKeystore(secrets)

	const release = "dify-it-azmi"
	secretName := release + "-shared-storage-secret"
	azure := map[string]string{
		"persistence.type":                         "azure-blob",
		"persistence.azureBlob.useManagedIdentity": "true",
	}

	plain := s.RenderPlainTemplate(release, "templates/shared/storage/storage-secret.yaml", secrets, azure)
	ext := s.RenderExternalTemplate(release, "templates/shared/storage/storage-secret-ext.yaml", secretName, azure)

	plain.Secret(secretName).Field("AZURE_BLOB_ACCOUNT_KEY").Equals("managedidentity")
	ext.Secret(secretName).Field("AZURE_BLOB_ACCOUNT_KEY").Equals("managedidentity")
}

// Compare the queue URL assembled by Helm and by the real External Secrets
// operator. The operator only has the raw Redis password at reconcile time.
func TestKnowledgeFSRedisURL(t *testing.T) {
	s := newSuite(t)
	secrets := DefaultSecrets()
	secrets.RedisPassword = "p@ss /+#"
	s.applyKeystore(secrets)

	const release = "dify-it-kfs"
	const name = release + "-knowledge-fs-secret"
	overrides := map[string]string{
		"knowledgeFs.enabled":    "true",
		"externalRedis.username": "ops bot",
		"externalRedis.useSSL":   "true",
		"externalRedis.db":       "4",
	}
	plain := s.RenderPlainTemplate(release, "templates/knowledge-fs/secret.yaml", secrets, merge(overrides, map[string]string{
		"knowledgeFs.capability.signingKid":        "it-kid",
		"knowledgeFs.capability.signingPrivateKey": "it-private",
		"knowledgeFs.capability.publicJwks":        "it-public",
		"knowledgeFs.durableDeletionHmacKey":       "it-hmac",
	}))
	ext := s.RenderExternalTemplate(release, "templates/knowledge-fs/secret-ext.yaml", name, overrides)
	for _, ns := range []*utils.Namespace{plain, ext} {
		ns.Secret(name).Field("KNOWLEDGE_QUEUE_REDIS_URL").Equals("rediss://ops%20bot:p%40ss%20%2F%2B%23@redis.internal.example:6379/4")
	}
}
