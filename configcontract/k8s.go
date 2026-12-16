package configcontract

import "fmt"

type K8sState struct {
	Deployments map[string]DeploymentEnv       `json:"deployments"`
	Secrets     map[string]map[string]struct{} `json:"secrets"`
	ConfigMaps  map[string]map[string]struct{} `json:"configmaps"`
}

type DeploymentEnv struct {
	Env map[string]EnvSource `json:"env"`
}

type EnvSource struct {
	Value     bool   `json:"value"`
	Literal   string `json:"literal,omitempty"`
	Secret    string `json:"secret,omitempty"`
	ConfigMap string `json:"configmap,omitempty"`
	Key       string `json:"key,omitempty"`
}

func ValidateK8s(catalog Catalog, env string, state K8sState) []Finding {
	var findings []Finding
	for _, manifest := range catalog.Manifests {
		expected := map[string]EnvVar{}
		for _, item := range manifest.Env {
			if item.AppliesTo(env) {
				expected[item.Name] = item
			}
		}
		byDeployment := map[string][]EnvVar{}
		for _, item := range expected {
			deployment := item.Kubernetes.Deployment
			if deployment == "" {
				continue
			}
			byDeployment[deployment] = append(byDeployment[deployment], item)
		}
		for deployment, items := range byDeployment {
			actual, ok := state.Deployments[deployment]
			if !ok {
				findings = append(findings, Finding{Module: manifest.Module, Code: "k8s.deployment.missing", Msg: fmt.Sprintf("deployment %s is missing", deployment)})
				continue
			}
			for _, item := range items {
				source, wired := actual.Env[item.Name]
				if item.Required && !wired {
					findings = append(findings, Finding{Module: manifest.Module, Name: item.Name, Code: "k8s.env.missing", Msg: fmt.Sprintf("deployment %s does not wire required env", deployment)})
					continue
				}
				if !wired {
					continue
				}
				findings = append(findings, validateEnvSource(manifest.Module, item, source)...)
			}
			if !manifest.AllowUnknownEnv {
				for name := range actual.Env {
					if _, ok := expected[name]; !ok {
						findings = append(findings, Finding{Module: manifest.Module, Name: name, Code: "k8s.env.unknown", Msg: fmt.Sprintf("deployment %s exposes env not declared in config contract", deployment)})
					}
				}
			}
		}
	}
	for _, manifest := range catalog.Manifests {
		for _, item := range manifest.Env {
			if !item.AppliesTo(env) {
				continue
			}
			if item.Kubernetes.Secret != "" {
				keys, ok := state.Secrets[item.Kubernetes.Secret]
				if !ok {
					findings = append(findings, Finding{Module: manifest.Module, Name: item.Name, Code: "k8s.secret.missing", Msg: fmt.Sprintf("secret %s is missing", item.Kubernetes.Secret)})
					continue
				}
				if _, ok := keys[item.Kubernetes.Key]; item.Kubernetes.Key != "" && !ok {
					findings = append(findings, Finding{Module: manifest.Module, Name: item.Name, Code: "k8s.secret.key.missing", Msg: fmt.Sprintf("secret %s key %s is missing", item.Kubernetes.Secret, item.Kubernetes.Key)})
				}
			}
			if item.Kubernetes.ConfigMap != "" {
				keys, ok := state.ConfigMaps[item.Kubernetes.ConfigMap]
				if !ok {
					findings = append(findings, Finding{Module: manifest.Module, Name: item.Name, Code: "k8s.configmap.missing", Msg: fmt.Sprintf("configmap %s is missing", item.Kubernetes.ConfigMap)})
					continue
				}
				if _, ok := keys[item.Kubernetes.Key]; item.Kubernetes.Key != "" && !ok {
					findings = append(findings, Finding{Module: manifest.Module, Name: item.Name, Code: "k8s.configmap.key.missing", Msg: fmt.Sprintf("configmap %s key %s is missing", item.Kubernetes.ConfigMap, item.Kubernetes.Key)})
				}
			}
		}
	}
	return findings
}

func validateEnvSource(module string, item EnvVar, source EnvSource) []Finding {
	var findings []Finding
	if item.Kubernetes.Value != "" {
		if !source.Value || source.Literal != item.Kubernetes.Value || source.Secret != "" || source.ConfigMap != "" {
			findings = append(findings, Finding{Module: module, Name: item.Name, Code: "k8s.env.literal.mismatch", Msg: fmt.Sprintf("expected literal value %q", item.Kubernetes.Value)})
		}
		return findings
	}
	if item.Kubernetes.Secret != "" {
		if source.Secret != item.Kubernetes.Secret || source.Key != item.Kubernetes.Key {
			findings = append(findings, Finding{Module: module, Name: item.Name, Code: "k8s.env.secret.ref.mismatch", Msg: fmt.Sprintf("expected secret %s key %s", item.Kubernetes.Secret, item.Kubernetes.Key)})
		}
		return findings
	}
	if item.Kubernetes.ConfigMap != "" {
		if source.ConfigMap != item.Kubernetes.ConfigMap || source.Key != item.Kubernetes.Key {
			findings = append(findings, Finding{Module: module, Name: item.Name, Code: "k8s.env.configmap.ref.mismatch", Msg: fmt.Sprintf("expected configmap %s key %s", item.Kubernetes.ConfigMap, item.Kubernetes.Key)})
		}
		return findings
	}
	if item.Kind == "secret" && source.Value {
		findings = append(findings, Finding{Module: module, Name: item.Name, Code: "k8s.env.secret.literal", Msg: "secret env var must not be wired as a literal value"})
	}
	return findings
}
