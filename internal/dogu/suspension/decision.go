package suspension

// Decision tells whether the HelmRelease of a dogu has to be suspended and why.
// The zero value means no suspension is required.
type Decision struct {
	Suspend bool
	// Reason is written to the Suspended condition of the dogu.
	Reason string
	// Message is written to the Suspended condition of the dogu.
	Message string
}
