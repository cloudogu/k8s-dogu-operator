package values

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
)

// Resolver determines the values a dogu gets: it reads the value files of the dogu's chart and assembles them.
// The assembler decides which values are added on top of the regular ones, e.g. for an upgrade or a migration from v2.
type Resolver struct {
	files     chartFiles
	assembler valueAssembler
}

// NewResolver creates a Resolver that reads the value files from the given chart and assembles them with the given assembler.
func NewResolver(files chartFiles, assembler valueAssembler) *Resolver {
	return &Resolver{files: files, assembler: assembler}
}

// Resolve returns the values of the dogu. The runtime patch template is optional, but must not be empty if the chart contains it.
func (r *Resolver) Resolve(ctx context.Context, dogu *v3beta1.Dogu) (Values, error) {
	valuesMeta, _, err := r.files.DoguMetaValues(ctx, dogu)
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve dogu metadata values: %w", err)
	}

	runtimePatchTemplate, found, err := r.files.RuntimePatchTemplate(ctx, dogu)
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve runtime patch template: %w", err)
	}

	if found && len(bytes.TrimSpace(runtimePatchTemplate)) == 0 {
		return nil, errors.New(RuntimePatchTemplateFileName + " must not be empty")
	}

	values, err := r.assembler.Assemble(ctx, dogu, valuesMeta, runtimePatchTemplate)
	if err != nil {
		return nil, fmt.Errorf("failed to assemble dogu values: %w", err)
	}

	return values, nil
}
