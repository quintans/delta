package delta

import (
	"errors"
	"iter"

	"github.com/quintans/ds/collections/linkedmap"
)

// ============ Scalar ======================

type LazyScalar[T any] struct {
	isSet   bool
	value   T
	fn      func() (T, error)
	isDirty bool
}

func NewLazy[T any](fn func() (T, error)) *LazyScalar[T] {
	return &LazyScalar[T]{isSet: false, fn: fn}
}

func (v *LazyScalar[T]) Get() (T, error) {
	if v.isSet {
		return v.value, nil
	}
	value, err := v.fn()
	if err != nil {
		var zero T
		return zero, err
	}
	v.value = value
	v.isSet = true
	return v.value, nil
}

func (v *LazyScalar[T]) Set(value T) {
	v.value = value
	v.isSet = true
	v.isDirty = true
}

type Change[T any] struct {
	Value T
}

func (v *LazyScalar[T]) Change() *Change[T] {
	if v.isDirty {
		return &Change[T]{Value: v.value}
	}
	return nil
}

type Scalar[T any] struct {
	LazyScalar[T]
}

func New[T any](value T) *Scalar[T] {
	return &Scalar[T]{
		LazyScalar: LazyScalar[T]{
			isSet: true,
			value: value,
		},
	}
}

func (e *Scalar[T]) Get() T {
	return e.value
}

// ============ Lazy Slice ======================

type Status int

const (
	Unchanged Status = iota
	Added
	Removed
	Modified
	Absent // looked up but not found. Used internally, it is never reported as a change.
)

type Identifiable[T comparable] interface {
	ID() T
}

type Item[T Identifiable[I], I comparable] struct {
	value  T
	status Status
	stored bool // the item is known to be in the store
}

type LazySlice[T Identifiable[I], I comparable] struct {
	isSet   bool
	isReset bool
	fetched *linkedmap.Map[I, Item[T, I]]
	loadAll func() ([]T, error) // loads all the items of the parent
	loadOne func(I) (T, error)  // loads a single item of the parent
}

// NewLazySlice creates a LazySlice with the items that belong to the parent identified by parentID.
//
// loadAll loads all the items of the parent.
//
// loadOne loads a single item of the parent. It must return ErrNotFound (it can be wrapped)
// if the item does not exist or if it does not belong to the parent.
func NewLazySlice[T Identifiable[I], I comparable, P any](
	parentID P,
	loadAll func(parentID P) ([]T, error),
	loadOne func(parentID P, id I) (T, error),
) *LazySlice[T, I] {
	return &LazySlice[T, I]{
		isSet:   false,
		loadAll: func() ([]T, error) { return loadAll(parentID) },
		loadOne: func(id I) (T, error) { return loadOne(parentID, id) },
		fetched: linkedmap.New[I, Item[T, I]](),
	}
}

// GetAll returns all the items of the parent, loading them on the first call.
func (s *LazySlice[T, I]) GetAll() (iter.Seq[T], error) {
	if s.isSet {
		return present(s.fetched.Values()), nil
	}
	values, err := s.loadAll()
	if err != nil {
		return nil, err
	}

	for _, v := range values {
		item, ok := s.fetched.Get(v.ID())
		switch {
		case !ok || item.status == Absent:
			item = Item[T, I]{value: v, status: Unchanged}
		case item.status == Added:
			item.status = Modified
		}
		item.stored = true
		s.fetched.Put(v.ID(), item)
	}

	// drop what turned out not to be in the store
	var missing []I
	for id, item := range s.fetched.Entries() {
		if !item.stored && (item.status == Removed || item.status == Absent) {
			missing = append(missing, id)
		}
	}
	for _, id := range missing {
		s.fetched.Delete(id)
	}

	s.isSet = true
	return present(s.fetched.Values()), nil
}

// present filters out the items that are removed or absent.
func present[T Identifiable[I], I comparable](it iter.Seq[Item[T, I]]) iter.Seq[T] {
	return func(yield func(T) bool) {
		for v := range it {
			if v.status == Removed || v.status == Absent {
				continue
			}
			if !yield(v.value) {
				return
			}
		}
	}
}

var ErrNotFound = errors.New("item not found")

// Get returns the parent's item with the given ID, loading it if needed.
// It returns ErrNotFound if the parent has no such item.
func (s *LazySlice[T, I]) Get(id I) (T, error) {
	item, exists := s.fetched.Get(id)
	if exists {
		if item.status == Absent || item.status == Removed {
			var zero T
			return zero, ErrNotFound
		}
		return item.value, nil
	}
	if s.isSet {
		var zero T
		return zero, ErrNotFound
	}

	value, err := s.loadOne(id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			// remember the miss, to avoid loading it again
			s.fetched.Put(id, Item[T, I]{status: Absent})
		}
		var zero T
		return zero, err
	}
	s.fetched.Put(value.ID(), Item[T, I]{value: value, status: Unchanged, stored: true})
	return value, nil
}

func (s *LazySlice[T, I]) SetAll(value []T) {
	s.isReset = true
	s.isSet = true
	s.fetched = linkedmap.New(linkedmap.WithCapacity[I, Item[T, I]](len(value)))
	for _, v := range value {
		s.fetched.Put(v.ID(), Item[T, I]{value: v, status: Added})
	}
}

// Set adds or replaces an item.
//
// The change is reported as Modified if the item is known to be in the store, otherwise as Added.
// While the items are not loaded, an item reported as Added may already be in the store.
func (s *LazySlice[T, I]) Set(value T) {
	item, _ := s.fetched.Get(value.ID())
	status := Added
	if item.stored {
		status = Modified
	}
	s.fetched.Put(value.ID(), Item[T, I]{value: value, status: status, stored: item.stored})
}

func (s *LazySlice[T, I]) Clear() {
	s.isSet = true
	s.isReset = true
	s.fetched.Clear()
}

// Remove removes the item with the given ID.
// It returns true if the item was present in memory. It does not trigger a load.
//
// The removal is reported unless the item is known not to be in the store.
func (s *LazySlice[T, I]) Remove(id I) bool {
	item, exists := s.fetched.Get(id)
	if exists && item.status == Absent {
		return false
	}
	wasPresent := exists && item.status != Removed

	if s.isSet && !item.stored {
		// everything is known, so the item is not in the store and there is nothing to remove from it
		s.fetched.Delete(id)
		return wasPresent
	}
	s.fetched.Put(id, Item[T, I]{status: Removed, stored: item.stored})
	return wasPresent
}

func (s *LazySlice[T, I]) IsReset() bool {
	return s.isReset
}

type Changes[T Identifiable[I], I comparable] struct {
	Reset bool
	Items iter.Seq[SliceChange[I, T]]
}

type SliceChange[I comparable, T any] struct {
	ID     I
	Value  T
	Status Status
}

func (s *LazySlice[T, I]) Changes() Changes[T, I] {
	return Changes[T, I]{
		Reset: s.isReset,
		Items: s.changesIterator(),
	}
}

func (s *LazySlice[T, I]) changesIterator() iter.Seq[SliceChange[I, T]] {
	it := s.fetched.Entries()
	return func(yield func(SliceChange[I, T]) bool) {
		for k, v := range it {
			if v.status == Unchanged || v.status == Absent {
				continue
			}
			change := SliceChange[I, T]{
				ID:     k,
				Value:  v.value,
				Status: v.status,
			}
			if !yield(change) {
				return
			}
		}
	}
}

type Slice[T Identifiable[I], I comparable] struct {
	LazySlice[T, I]
}

func NewSlice[T Identifiable[I], I comparable](value []T) *Slice[T, I] {
	fetched := linkedmap.New(linkedmap.WithCapacity[I, Item[T, I]](len(value)))
	for _, v := range value {
		fetched.Put(v.ID(), Item[T, I]{value: v, status: Unchanged, stored: true})
	}
	return &Slice[T, I]{
		LazySlice: LazySlice[T, I]{
			isSet:   true,
			fetched: fetched,
		},
	}
}

func (e *Slice[T, I]) GetAll() iter.Seq[T] {
	return present(e.fetched.Values())
}

// Get returns the item with the given ID and whether it is present.
func (e *Slice[T, I]) Get(id I) (T, bool) {
	item, exists := e.fetched.Get(id)
	if !exists || item.status == Removed || item.status == Absent {
		var zero T
		return zero, false
	}
	return item.value, true
}
