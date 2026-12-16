package env

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLoadLocalDotEnvForEnvKeysLoadsModuleFiles(t *testing.T) {
	restoreRoots := stubLocalDotEnvSearchRoots(t, func() []string { return []string{mustGetwd(t)} })
	defer restoreRoots()
	restoreTestDetection := stubRunningUnderGoTest(t, false)
	defer restoreTestDetection()

	temp := t.TempDir()
	moduleDir := filepath.Join(temp, "modules", "auth")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatalf("mkdir module dir: %v", err)
	}
	writeFile(t, filepath.Join(moduleDir, "config.env.yaml"), "module: auth\n")
	writeFile(t, filepath.Join(moduleDir, ".env"), "AUTH_DB_DSN=postgres://from-env\nHTTP_ADDR=:8081\n")
	writeFile(t, filepath.Join(moduleDir, ".env.local"), "AUTH_DB_DSN=postgres://from-local\nAUTH_ISSUER=https://auth.local\n")

	restore := chdir(t, temp)
	defer restore()
	t.Setenv("APP_ENV", "dev")
	unsetEnv(t, "AUTH_DB_DSN")
	unsetEnv(t, "HTTP_ADDR")
	unsetEnv(t, "AUTH_ISSUER")

	if err := LoadLocalDotEnvForEnvKeys("AUTH_DB_DSN"); err != nil {
		t.Fatalf("LoadLocalDotEnvForEnvKeys: %v", err)
	}
	if got := os.Getenv("AUTH_DB_DSN"); got != "postgres://from-local" {
		t.Fatalf("AUTH_DB_DSN = %q", got)
	}
	if got := os.Getenv("HTTP_ADDR"); got != ":8081" {
		t.Fatalf("HTTP_ADDR = %q", got)
	}
	if got := os.Getenv("AUTH_ISSUER"); got != "https://auth.local" {
		t.Fatalf("AUTH_ISSUER = %q", got)
	}
}

func TestLoadLocalDotEnvForEnvKeysPreservesExistingOSEnv(t *testing.T) {
	restoreRoots := stubLocalDotEnvSearchRoots(t, func() []string { return []string{mustGetwd(t)} })
	defer restoreRoots()
	restoreTestDetection := stubRunningUnderGoTest(t, false)
	defer restoreTestDetection()

	temp := t.TempDir()
	moduleDir := filepath.Join(temp, "modules", "school")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatalf("mkdir module dir: %v", err)
	}
	writeFile(t, filepath.Join(moduleDir, "config.env.yaml"), "module: school\n")
	writeFile(t, filepath.Join(moduleDir, ".env.local"), "SCHOOL_DB_DSN=postgres://from-file\nSCHOOL_AUTH_AUDIENCE=school\n")

	restore := chdir(t, temp)
	defer restore()
	t.Setenv("APP_ENV", "dev")
	t.Setenv("SCHOOL_DB_DSN", "postgres://from-os")
	unsetEnv(t, "SCHOOL_AUTH_AUDIENCE")

	if err := LoadLocalDotEnvForEnvKeys("SCHOOL_DB_DSN"); err != nil {
		t.Fatalf("LoadLocalDotEnvForEnvKeys: %v", err)
	}
	if got := os.Getenv("SCHOOL_DB_DSN"); got != "postgres://from-os" {
		t.Fatalf("SCHOOL_DB_DSN = %q", got)
	}
	if got := os.Getenv("SCHOOL_AUTH_AUDIENCE"); got != "school" {
		t.Fatalf("SCHOOL_AUTH_AUDIENCE = %q", got)
	}
}

func TestLoadLocalDotEnvForEnvKeysSkipsDevFilesUnderGoTest(t *testing.T) {
	restoreRoots := stubLocalDotEnvSearchRoots(t, func() []string { return []string{mustGetwd(t)} })
	defer restoreRoots()

	temp := t.TempDir()
	moduleDir := filepath.Join(temp, "modules", "auth")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatalf("mkdir module dir: %v", err)
	}
	writeFile(t, filepath.Join(moduleDir, "config.env.yaml"), "module: auth\n")
	writeFile(t, filepath.Join(moduleDir, ".env.local"), "AUTH_PROVISIONING_AI_URL=http://ai.from-dotenv\n")

	restore := chdir(t, temp)
	defer restore()
	t.Setenv("APP_ENV", "dev")
	unsetEnv(t, "AUTH_PROVISIONING_AI_URL")

	if err := LoadLocalDotEnvForEnvKeys("AUTH_DB_DSN"); err != nil {
		t.Fatalf("LoadLocalDotEnvForEnvKeys: %v", err)
	}
	if got := os.Getenv("AUTH_PROVISIONING_AI_URL"); got != "" {
		t.Fatalf("developer dotenv loaded under go test: %q", got)
	}
}

func TestLoadLocalDotEnvForEnvKeysLoadsVisibleSITProfileForServiceBinary(t *testing.T) {
	restoreRoots := stubLocalDotEnvSearchRoots(t, func() []string { return []string{mustGetwd(t)} })
	defer restoreRoots()
	restoreTestDetection := stubRunningUnderGoTest(t, false)
	defer restoreTestDetection()

	temp := t.TempDir()
	moduleDir := filepath.Join(temp, "modules", "ai")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatalf("mkdir module dir: %v", err)
	}
	writeFile(t, filepath.Join(moduleDir, "config.env.yaml"), "module: ai\n")
	writeFile(t, filepath.Join(moduleDir, ".env.local"), "HTTP_ADDR=:8092\n")
	writeFile(t, filepath.Join(temp, "env.sit.local"), "AI_DB_DSN=postgres://sit-profile\n")

	restore := chdir(t, temp)
	defer restore()
	t.Setenv("APP_ENV", "dev")
	unsetEnv(t, "AI_DB_DSN")

	if err := LoadLocalDotEnvForEnvKeys("AI_DB_DSN"); err != nil {
		t.Fatalf("LoadLocalDotEnvForEnvKeys: %v", err)
	}
	if got := os.Getenv("AI_DB_DSN"); got != "postgres://sit-profile" {
		t.Fatalf("AI_DB_DSN = %q", got)
	}
}

func TestLoadLocalDotEnvForEnvKeysSkipsSITProfileUnderGoTest(t *testing.T) {
	restoreRoots := stubLocalDotEnvSearchRoots(t, func() []string { return []string{mustGetwd(t)} })
	defer restoreRoots()
	restoreTestDetection := stubRunningUnderGoTest(t, true)
	defer restoreTestDetection()

	temp := t.TempDir()
	moduleDir := filepath.Join(temp, "modules", "ai")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatalf("mkdir module dir: %v", err)
	}
	writeFile(t, filepath.Join(moduleDir, "config.env.yaml"), "module: ai\n")
	writeFile(t, filepath.Join(temp, "env.sit.local"), "AI_DB_DSN=postgres://sit-must-not-load\n")

	restore := chdir(t, temp)
	defer restore()
	t.Setenv("APP_ENV", "dev")
	unsetEnv(t, "AI_DB_DSN")

	if err := LoadLocalDotEnvForEnvKeys("AI_DB_DSN"); err != nil {
		t.Fatalf("LoadLocalDotEnvForEnvKeys: %v", err)
	}
	if got := os.Getenv("AI_DB_DSN"); got != "" {
		t.Fatalf("AI_DB_DSN loaded under go test: %q", got)
	}
}

func TestLoadLocalDotEnvForEnvKeysSkipsNonDevByDefault(t *testing.T) {
	restoreRoots := stubLocalDotEnvSearchRoots(t, func() []string { return []string{mustGetwd(t)} })
	defer restoreRoots()

	temp := t.TempDir()
	moduleDir := filepath.Join(temp, "modules", "auth")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatalf("mkdir module dir: %v", err)
	}
	writeFile(t, filepath.Join(moduleDir, "config.env.yaml"), "module: auth\n")
	writeFile(t, filepath.Join(moduleDir, ".env.local"), "AUTH_DB_DSN=postgres://from-file\n")

	restore := chdir(t, temp)
	defer restore()
	t.Setenv("APP_ENV", "sit")
	t.Setenv("EDUCATION_LOAD_DOTENV", "")
	unsetEnv(t, "AUTH_DB_DSN")

	if err := LoadLocalDotEnvForEnvKeys("AUTH_DB_DSN"); err != nil {
		t.Fatalf("LoadLocalDotEnvForEnvKeys: %v", err)
	}
	if got := os.Getenv("AUTH_DB_DSN"); got != "" {
		t.Fatalf("AUTH_DB_DSN = %q", got)
	}
}

func TestLoadLocalDotEnvForEnvKeysSkipsTestEnvironment(t *testing.T) {
	restoreRoots := stubLocalDotEnvSearchRoots(t, func() []string { return []string{mustGetwd(t)} })
	defer restoreRoots()

	temp := t.TempDir()
	moduleDir := filepath.Join(temp, "modules", "auth")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatalf("mkdir module dir: %v", err)
	}
	writeFile(t, filepath.Join(moduleDir, "config.env.yaml"), "module: auth\n")
	writeFile(t, filepath.Join(moduleDir, ".env.local"), "AUTH_DB_DSN=postgres://sit-must-not-load\n")

	restore := chdir(t, temp)
	defer restore()
	t.Setenv("APP_ENV", "test")
	t.Setenv("EDUCATION_LOAD_DOTENV", "true")
	unsetEnv(t, "AUTH_DB_DSN")

	if err := LoadLocalDotEnvForEnvKeys("AUTH_DB_DSN"); err != nil {
		t.Fatalf("LoadLocalDotEnvForEnvKeys: %v", err)
	}
	if got := os.Getenv("AUTH_DB_DSN"); got != "" {
		t.Fatalf("AUTH_DB_DSN loaded during tests: %q", got)
	}
}

func TestLoadLocalDotEnvForModulesForcedLoadsModuleFilesOutsideDev(t *testing.T) {
	restoreRoots := stubLocalDotEnvSearchRoots(t, func() []string { return []string{mustGetwd(t)} })
	defer restoreRoots()

	temp := t.TempDir()
	moduleDir := filepath.Join(temp, "modules", "social")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatalf("mkdir module dir: %v", err)
	}
	writeFile(t, filepath.Join(moduleDir, "config.env.yaml"), "module: social\n")
	writeFile(t, filepath.Join(moduleDir, ".env"), "SOCIAL_SECRET_STORE_PROVIDER=local\nSOCIAL_SECRET_KEY_ID=social-default\n")

	restore := chdir(t, temp)
	defer restore()
	t.Setenv("APP_ENV", "sit")
	t.Setenv("EDUCATION_LOAD_DOTENV", "")
	unsetEnv(t, "SOCIAL_SECRET_STORE_PROVIDER")
	unsetEnv(t, "SOCIAL_SECRET_KEY_ID")

	if err := LoadLocalDotEnvForModulesForced("social"); err != nil {
		t.Fatalf("LoadLocalDotEnvForModulesForced: %v", err)
	}
	if got := os.Getenv("SOCIAL_SECRET_STORE_PROVIDER"); got != "local" {
		t.Fatalf("SOCIAL_SECRET_STORE_PROVIDER = %q", got)
	}
	if got := os.Getenv("SOCIAL_SECRET_KEY_ID"); got != "social-default" {
		t.Fatalf("SOCIAL_SECRET_KEY_ID = %q", got)
	}
}

func TestLoadLocalDotEnvForModulesForcedOverridesBlankInheritedEnv(t *testing.T) {
	restoreRoots := stubLocalDotEnvSearchRoots(t, func() []string { return []string{mustGetwd(t)} })
	defer restoreRoots()

	temp := t.TempDir()
	moduleDir := filepath.Join(temp, "modules", "social")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatalf("mkdir module dir: %v", err)
	}
	writeFile(t, filepath.Join(moduleDir, "config.env.yaml"), "module: social\n")
	writeFile(t, filepath.Join(moduleDir, ".env"), "SOCIAL_SECRET_STORE_PROVIDER=local\nSOCIAL_SECRET_KEY_ID=social-default\n")

	restore := chdir(t, temp)
	defer restore()
	t.Setenv("APP_ENV", "sit")
	t.Setenv("EDUCATION_LOAD_DOTENV", "")
	t.Setenv("SOCIAL_SECRET_STORE_PROVIDER", "")
	t.Setenv("SOCIAL_SECRET_KEY_ID", "")

	if err := LoadLocalDotEnvForModulesForced("social"); err != nil {
		t.Fatalf("LoadLocalDotEnvForModulesForced: %v", err)
	}
	if got := os.Getenv("SOCIAL_SECRET_STORE_PROVIDER"); got != "local" {
		t.Fatalf("SOCIAL_SECRET_STORE_PROVIDER = %q", got)
	}
	if got := os.Getenv("SOCIAL_SECRET_KEY_ID"); got != "social-default" {
		t.Fatalf("SOCIAL_SECRET_KEY_ID = %q", got)
	}
}

func TestLocalDotEnvModuleDirsIncludesSourceTreeWhenCWDIsElsewhere(t *testing.T) {
	temp := t.TempDir()
	restore := chdir(t, temp)
	defer restore()

	dirs := localDotEnvModuleDirs("social")
	want := filepath.Clean(filepath.Join(repoRootFromSource(t), "modules", "social"))
	for _, dir := range dirs {
		if filepath.Clean(dir) == want {
			return
		}
	}
	t.Fatalf("localDotEnvModuleDirs(%q) = %v, want to contain %q", "social", dirs, want)
}

func TestParseDotEnvLine(t *testing.T) {
	tests := []struct {
		name      string
		line      string
		wantKey   string
		wantValue string
		wantOK    bool
	}{
		{name: "plain", line: "A=value", wantKey: "A", wantValue: "value", wantOK: true},
		{name: "export", line: "export A=value", wantKey: "A", wantValue: "value", wantOK: true},
		{name: "comment", line: "A=value # comment", wantKey: "A", wantValue: "value", wantOK: true},
		{name: "quoted", line: `A="hello # world"`, wantKey: "A", wantValue: "hello # world", wantOK: true},
		{name: "single quoted", line: `A='hello world'`, wantKey: "A", wantValue: "hello world", wantOK: true},
		{name: "blank", line: "  ", wantOK: false},
		{name: "invalid", line: "1A=value", wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotKey, gotValue, gotOK := parseDotEnvLine(tt.line)
			if gotOK != tt.wantOK || gotKey != tt.wantKey || gotValue != tt.wantValue {
				t.Fatalf("parseDotEnvLine() = (%q, %q, %v), want (%q, %q, %v)", gotKey, gotValue, gotOK, tt.wantKey, tt.wantValue, tt.wantOK)
			}
		})
	}
}

func writeFile(t *testing.T, path string, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func chdir(t *testing.T, dir string) func() {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir %s: %v", dir, err)
	}
	return func() {
		if err := os.Chdir(wd); err != nil {
			t.Fatalf("restore cwd: %v", err)
		}
	}
}

func unsetEnv(t *testing.T, key string) {
	t.Helper()
	old, ok := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("unset %s: %v", key, err)
	}
	t.Cleanup(func() {
		if ok {
			_ = os.Setenv(key, old)
		} else {
			_ = os.Unsetenv(key)
		}
	})
}

func repoRootFromSource(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func stubLocalDotEnvSearchRoots(t *testing.T, fn func() []string) func() {
	t.Helper()
	old := localDotEnvSearchRootsFunc
	localDotEnvSearchRootsFunc = fn
	return func() {
		localDotEnvSearchRootsFunc = old
	}
}

func stubRunningUnderGoTest(t *testing.T, value bool) func() {
	t.Helper()
	old := runningUnderGoTestFunc
	runningUnderGoTestFunc = func() bool { return value }
	return func() { runningUnderGoTestFunc = old }
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return wd
}
