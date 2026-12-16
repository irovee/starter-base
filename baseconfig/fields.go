package baseconfig

func RequiredString(key string) Field {
	return Field{Key: key, Required: true}
}

func OptionalString(key string, defaultValue string) Field {
	return Field{Key: key, Default: defaultValue}
}

func InsecureDefaultString(key string, defaultValue string) Field {
	return Field{Key: key, Default: defaultValue, InsecureDefault: true}
}

func SensitiveString(key string, required bool) Field {
	return Field{Key: key, Required: required, Sensitive: true}
}

func Bool(key string, defaultValue string) Field {
	return Field{Key: key, Default: defaultValue, Parse: ParseBool}
}

func Int(key string, defaultValue string) Field {
	return Field{Key: key, Default: defaultValue, Parse: ParseInt}
}

func Duration(key string, defaultValue string) Field {
	return Field{Key: key, Default: defaultValue, Parse: ParseDuration}
}
