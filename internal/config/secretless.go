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
