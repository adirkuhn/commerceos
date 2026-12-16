package collections_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcollections "github.com/adirkuhn/commerceos/application/collections"
	apppms "github.com/adirkuhn/commerceos/application/pms"
	"github.com/adirkuhn/commerceos/domain/collections"
	pmsDomain "github.com/adirkuhn/commerceos/domain/pms"
)

const productID = "p-1"

// fakeProducts stands in for the PMS get-product use case.
type fakeProducts struct{ err error }

func (f fakeProducts) Execute(_ context.Context, id string) (*apppms.ProductDetail, error) {
	if f.err != nil {
		return nil, f.err
	}
	if id != productID {
		return nil, pmsDomain.ErrProductNotFound
	}
	return &apppms.ProductDetail{Product: pmsDomain.Product{ID: id}}, nil
}

// fakeMembership pages its collections like the real repo, so the use
// case's paging is exercised too.
type fakeMembership struct {
	list       []collections.Collection
	manual     map[string][]string
	resolved   map[string][]string
	listErr    error
	manualErr  error
	resolveErr error
	limits     []int
}

func (f *fakeMembership) List(_ context.Context, publishedOnly bool, limit, offset int) ([]collections.Collection, int64, error) {
	if f.listErr != nil {
		return nil, 0, f.listErr
	}
	if publishedOnly {
		return nil, 0, errors.New("the product page lists hidden collections too")
	}
	end := min(offset+limit, len(f.list))
	if offset > end {
		offset = end
	}
	return f.list[offset:end], int64(len(f.list)), nil
}

func (f *fakeMembership) ManualProducts(_ context.Context, id string) ([]string, error) {
	if f.manualErr != nil {
		return nil, f.manualErr
	}
	return f.manual[id], nil
}

func (f *fakeMembership) ResolveProductIDs(_ context.Context, c collections.Collection, limit int) ([]string, error) {
	if f.resolveErr != nil {
		return nil, f.resolveErr
	}
	f.limits = append(f.limits, limit)
	return f.resolved[c.ID], nil
}

func manual(id string) collections.Collection {
	return collections.Collection{ID: id, Draft: collections.Draft{Name: "Manual " + id, Type: collections.TypeManual}}
}

func smart(id string) collections.Collection {
	return collections.Collection{ID: id, Draft: collections.Draft{Name: "Smart " + id, Type: collections.TypeSmart, Published: true}}
}

func runProductCollections(t *testing.T, m *fakeMembership, products fakeProducts, id string) ([]collections.Collection, error) {
	t.Helper()
	return appcollections.NewListProductCollectionsUseCase(mockDB(t), products, m).Execute(ctx, id)
}

func ids(cs []collections.Collection) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.ID
	}
	return out
}

func TestListProductCollections_Manual(t *testing.T) {
	m := &fakeMembership{
		list:   []collections.Collection{manual("m1"), manual("m2")},
		manual: map[string][]string{"m1": {"p-0", productID}, "m2": {"p-9"}},
	}
	got, err := runProductCollections(t, m, fakeProducts{}, productID)
	require.NoError(t, err)
	assert.Equal(t, []string{"m1"}, ids(got))
	assert.Equal(t, "Manual m1", got[0].Name)
}

func TestListProductCollections_Smart(t *testing.T) {
	m := &fakeMembership{
		list:     []collections.Collection{smart("s1"), smart("s2")},
		resolved: map[string][]string{"s1": {"p-7"}, "s2": {productID}},
	}
	got, err := runProductCollections(t, m, fakeProducts{}, productID)
	require.NoError(t, err)
	assert.Equal(t, []string{"s2"}, ids(got))
	// The rules are evaluated as the storefront does, up to its cap.
	assert.Equal(t, []int{appcollections.MaxResolvedProducts, appcollections.MaxResolvedProducts}, m.limits)
}

func TestListProductCollections_Both(t *testing.T) {
	m := &fakeMembership{
		list:     []collections.Collection{manual("m1"), smart("s1")},
		manual:   map[string][]string{"m1": {productID}},
		resolved: map[string][]string{"s1": {productID}},
	}
	got, err := runProductCollections(t, m, fakeProducts{}, productID)
	require.NoError(t, err)
	assert.Equal(t, []string{"m1", "s1"}, ids(got))
}

func TestListProductCollections_PagesThroughEveryCollection(t *testing.T) {
	m := &fakeMembership{manual: map[string][]string{}}
	for i := 0; i < 250; i++ {
		c := manual(fmt.Sprintf("m%d", i))
		m.list = append(m.list, c)
	}
	m.manual["m249"] = []string{productID}
	got, err := runProductCollections(t, m, fakeProducts{}, productID)
	require.NoError(t, err)
	assert.Equal(t, []string{"m249"}, ids(got))
}

func TestListProductCollections_None(t *testing.T) {
	m := &fakeMembership{list: []collections.Collection{manual("m1"), smart("s1")}}
	got, err := runProductCollections(t, m, fakeProducts{}, productID)
	require.NoError(t, err)
	assert.NotNil(t, got)
	assert.Empty(t, got)
}

func TestListProductCollections_ProductNotFound(t *testing.T) {
	_, err := runProductCollections(t, &fakeMembership{}, fakeProducts{}, "nope")
	assert.ErrorIs(t, err, pmsDomain.ErrProductNotFound)
}

func TestListProductCollections_RepoErrors(t *testing.T) {
	boom := errors.New("boom")
	cases := map[string]struct {
		m        *fakeMembership
		products fakeProducts
	}{
		"product lookup": {&fakeMembership{}, fakeProducts{err: boom}},
		"list":           {&fakeMembership{listErr: boom}, fakeProducts{}},
		"manual":         {&fakeMembership{list: []collections.Collection{manual("m1")}, manualErr: boom}, fakeProducts{}},
		"resolve":        {&fakeMembership{list: []collections.Collection{smart("s1")}, resolveErr: boom}, fakeProducts{}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := runProductCollections(t, tc.m, tc.products, productID)
			assert.ErrorIs(t, err, boom)
			assert.Contains(t, err.Error(), "listProductCollections")
		})
	}
}
