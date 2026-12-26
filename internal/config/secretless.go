package config

// SecretStoreError is a save refused because the OS keyring did not take a
// secret. Nothing was written.
type SecretStoreError struct {
	Profile, Field      string
	Unavailable, Locked bool // neither: it failed for a reason only the cause gives
	err                 error
}

func (e *SecretStoreError) Error() string { return e.err.Error() }
func (e *SecretStoreError) Unwrap() error { return e.err }

// WithoutNewSecrets is a with every secret that saving would have to put in the
// keyring left out. One the keyring already holds stays.
func (a Auth) WithoutNewSecrets() Auth {
	for _, sf := range a.secretFields() {
		if *sf.ptr != keyringSentinel {
			*sf.ptr = ""
		}
	}
	return a
}

// KeepingStored is a, pointing again at the keyring entry old used for field,
// when a leaves that field empty and signs in as the same client old did.
func (a Auth) KeepingStored(old Auth, field string) Auth {
	if a.Method != old.Method || a.ClientID != old.ClientID || a.TokenURL != old.TokenURL {
		return a
	}
	was := old.secretFields()
	for i, sf := range a.secretFields() {
		if sf.name == field && *sf.ptr == "" && *was[i].ptr == keyringSentinel {
			*sf.ptr = keyringSentinel
		}
	}
	return a
}
