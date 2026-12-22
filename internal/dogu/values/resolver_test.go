package values

import (
	"context"
	"testing"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolver_Resolve(t *testing.T) {
	ctx := context.Background()

	t.Run("assembles the value files of the chart", func(t *testing.T) {
		dogu := &v3beta1.Dogu{}
		meta := []byte("metavalues: {}")
		patch := []byte("---\nkey: value")
		chart := newMockChartFiles(t)
		chart.EXPECT().DoguMetaValues(ctx, dogu).Return(meta, true, nil)
		chart.EXPECT().RuntimePatchTemplate(ctx, dogu).Return(patch, true, nil)
		assembler := newMockValueAssembler(t)
		assembler.EXPECT().Assemble(ctx, dogu, meta, patch).Return(Values{"foo": "bar"}, nil)

		got, err := NewResolver(chart, assembler).Resolve(ctx, dogu)

		require.NoError(t, err)
		assert.Equal(t, Values{"foo": "bar"}, got)
	})

	t.Run("fails to read the dogu metadata values", func(t *testing.T) {
		dogu := &v3beta1.Dogu{}
		chart := newMockChartFiles(t)
		chart.EXPECT().DoguMetaValues(ctx, dogu).Return(nil, false, assert.AnError)

		_, err := NewResolver(chart, newMockValueAssembler(t)).Resolve(ctx, dogu)

		require.ErrorIs(t, err, assert.AnError)
		assert.ErrorContains(t, err, "failed to retrieve dogu metadata values")
	})

	t.Run("fails to assemble the values", func(t *testing.T) {
		dogu := &v3beta1.Dogu{}
		chart := newMockChartFiles(t)
		chart.EXPECT().DoguMetaValues(ctx, dogu).Return(nil, false, nil)
		chart.EXPECT().RuntimePatchTemplate(ctx, dogu).Return(nil, false, nil)
		assembler := newMockValueAssembler(t)
		assembler.EXPECT().Assemble(ctx, dogu, []byte(nil), []byte(nil)).Return(nil, assert.AnError)

		_, err := NewResolver(chart, assembler).Resolve(ctx, dogu)

		require.ErrorIs(t, err, assert.AnError)
		assert.ErrorContains(t, err, "failed to assemble dogu values")
	})
}

func TestResolver_Resolve_RuntimePatchTemplate(t *testing.T) {
	ctx := context.Background()

	for _, tt := range []struct {
		name          string
		found         bool
		source        []byte
		retrievalErr  error
		errorContains string
	}{
		{name: "absent file is optional"},
		{name: "present nil file fails", found: true, errorContains: "runtime-patch-tpl.yaml must not be empty"},
		{name: "present empty file fails", found: true, source: []byte{}, errorContains: "runtime-patch-tpl.yaml must not be empty"},
		{name: "present whitespace file fails", found: true, source: []byte("\t\n    "), errorContains: "runtime-patch-tpl.yaml must not be empty"},
		{name: "present YAML remains present", found: true, source: []byte("---\nkey: value")},
		{name: "retrieval error stops assembly", retrievalErr: assert.AnError, errorContains: "failed to retrieve runtime patch template"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dogu := &v3beta1.Dogu{}
			chart := newMockChartFiles(t)
			chart.EXPECT().DoguMetaValues(ctx, dogu).Return(nil, false, nil).Once()
			chart.EXPECT().RuntimePatchTemplate(ctx, dogu).Return(tt.source, tt.found, tt.retrievalErr).Once()
			assembler := newMockValueAssembler(t)
			if tt.errorContains == "" {
				assembler.EXPECT().Assemble(ctx, dogu, []byte(nil), tt.source).Return(Values{}, nil).Once()
			}

			got, err := NewResolver(chart, assembler).Resolve(ctx, dogu)

			if tt.errorContains != "" {
				require.ErrorContains(t, err, tt.errorContains)
				if tt.retrievalErr != nil {
					assert.ErrorIs(t, err, tt.retrievalErr)
				}
				assert.Nil(t, got)
			} else {
				require.NoError(t, err)
				assert.Equal(t, Values{}, got)
			}
		})
	}
}
