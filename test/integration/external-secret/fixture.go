package externalsecret

import "fmt"

// Secrets is the single source of truth for every secret-bearing value under
// test. The exact same literals feed BOTH code paths:
//
//   - PlainSetValues() -> `helm --set` overrides for the plain-Secret render
//     (global.externalSecret.enabled=false).
//   - Keystore()       -> the flat dot-path "dify" keystore Secret that the
//     external-secrets operator extracts from for the ExternalSecret render.
//
// Because both are derived from this one struct, the plain and external code
// paths can never silently drift apart (the class of bug the old bash script
// invited by hand-copying ~30 literals into two heredocs).
type Secrets struct {
	AppSecretKey         string
	InnerApiKey          string
	NotionInternalSecret string

	GithubClientID     string
	GithubClientSecret string
	GoogleClientID     string
	GoogleClientSecret string

	EnterprisePwEncKey     string
	EnterpriseAdminSalt    string
	EnterpriseAppSecretKey string
	AppRunnerSigningKey    string
	WebappPassportKey      string

	AgentBackendServerSecretKey string
	AgentRuntimeAuthToken       string

	DBPassDify         string
	DBPassEnterprise   string
	DBPassAudit        string
	DBPassPluginDaemon string

	RedisHost     string
	RedisPort     string
	RedisPassword string

	QdrantAPIKey string

	S3AccessKey string
	S3SecretKey string

	ResendAPIKey string

	ImageRepoSecret   string
	GithubAccessToken string
	GeneratorConf     string
}

// DefaultSecrets returns a fully populated Secrets with deterministic literals.
func DefaultSecrets() Secrets {
	return Secrets{
		AppSecretKey:         "it-app-secret-key-1a2b3c",
		InnerApiKey:          "it-inner-api-key-4d5e6f",
		NotionInternalSecret: "it-notion-internal-secret",

		GithubClientID:     "it-github-client-id",
		GithubClientSecret: "it-github-client-secret",
		GoogleClientID:     "it-google-client-id",
		GoogleClientSecret: "it-google-client-secret",

		EnterprisePwEncKey:     "it-enterprise-pw-encryption-key",
		EnterpriseAdminSalt:    "it-enterprise-admin-apis-salt",
		EnterpriseAppSecretKey: "it-enterprise-app-secret-key",
		AppRunnerSigningKey:    "it-app-runner-control-signing-key",
		WebappPassportKey:      "it-webapp-passport-signing-key",

		AgentBackendServerSecretKey: "it-agent-backend-server-secret-key",
		AgentRuntimeAuthToken:       "it-agent-runtime-auth-token",

		DBPassDify:         "it-db-pass-dify",
		DBPassEnterprise:   "it-db-pass-enterprise",
		DBPassAudit:        "it-db-pass-audit",
		DBPassPluginDaemon: "it-db-pass-plugin-daemon",

		RedisHost:     "redis.internal.example",
		RedisPort:     "6379",
		RedisPassword: "it-redis-password",

		QdrantAPIKey: "it-qdrant-api-key",

		S3AccessKey: "it-s3-access-key",
		S3SecretKey: "it-s3-secret-key",

		ResendAPIKey: "it-resend-api-key",

		ImageRepoSecret:   "image-repo-secret",
		GithubAccessToken: "it-plugin-connector-github-token",
		GeneratorConf:     "repo: langgenius",
	}
}

// Composite Redis URLs are built with the exact same formula the plain-Secret
// templates use (see shared/celery/celery-secret.yaml and
// agent-backend/agent-backend-secret.yaml -> dify.redis.dsn). Since the
// password/host/port are plain alphanumerics, no urlquery-escaping differences
// are possible between the two code paths.

// CeleryBrokerURL mirrors celery.brokerUrl (redis db 0).
func (s Secrets) CeleryBrokerURL() string {
	return fmt.Sprintf("redis://:%s@%s:%s/0", s.RedisPassword, s.RedisHost, s.RedisPort)
}

// AgentBackendRedisURL mirrors agentBackend.redisUrl (redis db 0).
func (s Secrets) AgentBackendRedisURL() string {
	return fmt.Sprintf("redis://:%s@%s:%s/0", s.RedisPassword, s.RedisHost, s.RedisPort)
}

// ExternalRedisDSN mirrors externalRedis.dsn (redis db 0).
func (s Secrets) ExternalRedisDSN() string {
	return fmt.Sprintf("redis://:%s@%s:%s/0", s.RedisPassword, s.RedisHost, s.RedisPort)
}

// PlainSetValues returns the `helm --set` overrides for the plain-Secret
// render: the secret literals inline, with externalSecret disabled. Composite
// URLs are intentionally absent -- the plain templates build them from the
// externalRedis.password + host + port set here.
func (s Secrets) PlainSetValues() map[string]string {
	return map[string]string{
		"global.externalSecret.enabled":                               "false",
		"global.appSecretKey":                                         s.AppSecretKey,
		"global.innerApiKey":                                          s.InnerApiKey,
		"global.integrations.notion.internalSecret":                   s.NotionInternalSecret,
		"api.oauth.github.clientId":                                   s.GithubClientID,
		"api.oauth.github.clientSecret":                               s.GithubClientSecret,
		"api.oauth.google.clientId":                                   s.GoogleClientID,
		"api.oauth.google.clientSecret":                               s.GoogleClientSecret,
		"agentBackend.serverSecretKey":                                s.AgentBackendServerSecretKey,
		"agentRuntime.authToken":                                      s.AgentRuntimeAuthToken,
		"enterprise.passwordEncryptionKey":                            s.EnterprisePwEncKey,
		"enterprise.adminAPIsSecretKeySalt":                           s.EnterpriseAdminSalt,
		"enterprise.appSecretKey":                                     s.EnterpriseAppSecretKey,
		"enterprise.appRunner.controlSigningKey":                      s.AppRunnerSigningKey,
		"enterprise.webappPassportSigningKey":                         s.WebappPassportKey,
		"plugin_connector.generatorConf":                              s.GeneratorConf,
		"plugin_connector.imageRepoSecret":                            s.ImageRepoSecret,
		"plugin_connector.github.accessToken":                         s.GithubAccessToken,
		"persistence.s3.accessKey":                                    s.S3AccessKey,
		"persistence.s3.secretKey":                                    s.S3SecretKey,
		"mail.resend.apiKey":                                          s.ResendAPIKey,
		"externalDatabase.databaseCredentials.dify.password":          s.DBPassDify,
		"externalDatabase.databaseCredentials.enterprise.password":    s.DBPassEnterprise,
		"externalDatabase.databaseCredentials.audit.password":         s.DBPassAudit,
		"externalDatabase.databaseCredentials.plugin_daemon.password": s.DBPassPluginDaemon,
		"externalRedis.password":                                      s.RedisPassword,
		"vectorDB.externalQdrant.apiKey":                              s.QdrantAPIKey,
	}
}

// Keystore returns the flat dot-path "dify" keystore contents. Field names
// mirror the dot-paths the *-secret-ext.yaml templates look up (see
// examples/external-secret-source.yaml). Values here must exactly equal the
// literals fed into PlainSetValues above (composite URLs are derived).
func (s Secrets) Keystore() map[string]string {
	return map[string]string{
		"global.appSecretKey":                                         s.AppSecretKey,
		"global.innerApiKey":                                          s.InnerApiKey,
		"global.integrations.notion.internalSecret":                   s.NotionInternalSecret,
		"api.oauth.github.clientId":                                   s.GithubClientID,
		"api.oauth.github.clientSecret":                               s.GithubClientSecret,
		"api.oauth.google.clientId":                                   s.GoogleClientID,
		"api.oauth.google.clientSecret":                               s.GoogleClientSecret,
		"agentBackend.serverSecretKey":                                s.AgentBackendServerSecretKey,
		"agentBackend.redisUrl":                                       s.AgentBackendRedisURL(),
		"agentRuntime.authToken":                                      s.AgentRuntimeAuthToken,
		"enterprise.passwordEncryptionKey":                            s.EnterprisePwEncKey,
		"enterprise.adminAPIsSecretKeySalt":                           s.EnterpriseAdminSalt,
		"enterprise.appSecretKey":                                     s.EnterpriseAppSecretKey,
		"enterprise.appRunner.controlSigningKey":                      s.AppRunnerSigningKey,
		"enterprise.webappPassportSigningKey":                         s.WebappPassportKey,
		"plugin_connector.generatorConf":                              s.GeneratorConf,
		"plugin_connector.imageRepoSecret":                            s.ImageRepoSecret,
		"plugin_connector.github.accessToken":                         s.GithubAccessToken,
		"persistence.s3.accessKey":                                    s.S3AccessKey,
		"persistence.s3.secretKey":                                    s.S3SecretKey,
		"mail.resend.apiKey":                                          s.ResendAPIKey,
		"externalDatabase.databaseCredentials.dify.password":          s.DBPassDify,
		"externalDatabase.databaseCredentials.enterprise.password":    s.DBPassEnterprise,
		"externalDatabase.databaseCredentials.audit.password":         s.DBPassAudit,
		"externalDatabase.databaseCredentials.plugin_daemon.password": s.DBPassPluginDaemon,
		"externalRedis.password":                                      s.RedisPassword,
		"celery.brokerUrl":                                            s.CeleryBrokerURL(),
		"externalRedis.dsn":                                           s.ExternalRedisDSN(),
		"vectorDB.externalQdrant.apiKey":                              s.QdrantAPIKey,
	}
}
