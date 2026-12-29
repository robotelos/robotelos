// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConceptsNameTheLinksMissingBetweenPageTypes(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	useShippedMetamodel(t, root)
	write := func(name, content string) { writeModelFixture(t, root, name, content) }
	write("raw/sources/SRC-001.md", "---\nid: SRC-001\ntype: source\ntitle: Order\n---\n")
	write("wiki/domain-terms/DT-001-order.md", "---\nid: DT-001\ntype: domain-term\ntitle: Order\nrelated: ['[[BB-001-ordering]]']\n---\n\n**Definition.** What a customer\nasks for.\n\nMore.\n")
	write("wiki/building-blocks/BB-001-ordering.md", "---\nid: BB-001\ntype: building-block\ntitle: Ordering\naliases: [ORDER]\n---\n")
	write("wiki/diagrams/DIA-001-order.md", "---\nid: DIA-001\ntype: diagram\ntitle: order\nshows: ['[[DT-001-order]]']\n---\n\nSee [[BB-001-ordering|the block]].\n")
	write("wiki/domain-terms/DT-002-cart.md", "---\nid: DT-002\ntype: domain-term\ntitle: Cart\naliases: [Basket]\n---\n")
	write("wiki/domain-terms/DT-003-basket.md", "---\nid: DT-003\ntype: domain-term\ntitle: Basket\n---\n")
	model, err := LoadModel(root)
	require.NoError(t, err)

	require.Equal(t, []Concept{
		{Title: "order", Pages: []ConceptPage{
			{ID: "DIA-001", Path: "wiki/diagrams/DIA-001-order.md"},
			{ID: "DT-001", Path: "wiki/domain-terms/DT-001-order.md", Definition: "What a customer asks for.", MissingLinks: []string{"DIA-001"}},
		}},
		{Title: "Ordering", Pages: []ConceptPage{
			{ID: "BB-001", Path: "wiki/building-blocks/BB-001-ordering.md", MissingLinks: []string{"DIA-001", "DT-001"}},
			{ID: "DIA-001", Path: "wiki/diagrams/DIA-001-order.md"},
			{ID: "DT-001", Path: "wiki/domain-terms/DT-001-order.md", Definition: "What a customer asks for.", MissingLinks: []string{"DIA-001"}},
		}},
	}, model.Concepts())
}
