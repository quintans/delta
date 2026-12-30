# Delta

A Go library that provides lazy loading and change tracking utilities for Domain-Driven Design (DDD) aggregates. It helps optimize performance by deferring expensive data loading operations until needed, while efficiently tracking changes for persistence.

[![Go Version](https://img.shields.io/badge/go-1.25+-blue.svg)](https://golang.org)
[![License](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)

## Features

- **🚀 Lazy Loading**: Defer expensive operations until the data is actually accessed
- **📊 Change Tracking**: Efficiently track what has been modified for optimized persistence
- **🔄 Generic Types**: Fully generic implementation with type safety
- **📝 DDD Support**: Designed specifically for Domain-Driven Design patterns
- **⚡ Performance**: Minimize database queries and memory usage

## Quick Start

```go
import "github.com/quintans/delta"

// Lazy single value
photoLoader := func() ([]byte, error) {
    return loadPhotoFromDatabase()
}
photo := delta.NewLazy(photoLoader)

// Lazy slice with change tracking
// The slice is bound to its parent: both loaders receive the parent ID
cars := delta.NewLazySlice(personID, loadCarsFromDatabase, loadCarFromDatabase)

// Access data (loads on first access)
photoData, err := photo.Get()
allCars, err := cars.GetAll()

// Modify and track changes
photo.Set(newPhotoData)
cars.Set(newCar)
cars.Remove(carId)

// Get only what changed
photoChange := photo.Change()
carChanges := cars.Changes()
```

## Core Components

### LazyScalar[T]

Lazy loading container for single values:

```go
// Create with loader function
lazy := delta.NewLazy(func() (string, error) {
    // Expensive operation
    return loadFromAPI(), nil
})

// Create with immediate value
eager := delta.New("immediate value")

// Access (loads once, caches result)
value, err := lazy.Get()

// Modify (marks as dirty)
lazy.Set("new value")

// Check for changes
if change := lazy.Change(); change != nil {
    fmt.Printf("Value changed to: %v", change.Value)
}
```

### LazySlice[T, I]

Lazy loading container for collections with change tracking:

```go
type Car struct {
    id   uuid.UUID
    make string
}

func (c *Car) ID() uuid.UUID { return c.id }

// Create lazy slice bound to the ID of the parent that owns the items
//
// LoadCars(ownerID uuid.UUID) ([]*Car, error)
//   loads all the items of the parent
// LoadCar(ownerID, carID uuid.UUID) (*Car, error)
//   loads one item of the parent. Must return delta.ErrNotFound
//   if it doesn't exist or belongs to another parent
cars := delta.NewLazySlice(personID, repository.LoadCars, repository.LoadCar)

// Access all items of the parent (loads on first access)
allCars, err := cars.GetAll()

// Access specific item (lazy loads if not already loaded)
car, err := cars.Get(carId)

// Modifications
cars.Set(newCar)        // Add or update
cars.Remove(carId)      // Mark for removal
cars.Clear()           // Clear all
cars.SetAll(newCars)   // Replace all

// Track changes
changes := cars.Changes()
for change := range changes.Items {
    switch change.Status {
    case delta.Added:
        fmt.Printf("Added: %v", change.Value)
    case delta.Modified:
        fmt.Printf("Modified: %v", change.Value)
    case delta.Removed:
        fmt.Printf("Removed ID: %v", change.ID)
    }
}
```

## Usage Patterns

### DDD Aggregate Example

```go
type Person struct {
    id      uuid.UUID
    version int
    name    string
    age     int
    photo   *delta.LazyScalar[[]byte]
    cars    *delta.LazySlice[*Car, uuid.UUID]
}

// Constructor for new entities (eager loading)
func NewPerson(name string, age int, photo []byte) *Person {
    photoScalar := delta.New(photo)
    carsSlice := delta.NewSlice([]*Car{})
    return &Person{
        id:      uuid.New(),
        version: 0, // until is persisted is zero
        name:    name,
        age:     age,
        photo:   &photoScalar.LazyScalar,
        cars:    &carsSlice.LazySlice,
    }
}

// Hydration for persistence (lazy loading)
func HydratePerson(id uuid.UUID, version int, name string, age int, 
    photo *delta.LazyScalar[[]byte], cars *delta.LazySlice[*Car, uuid.UUID]) *Person {
    return &Person{
        id:      id,
        version: version,
        name:    name,
        age:     age,
        photo:   photo,
        cars:    cars,
    }
}

func (p *Person) Photo() ([]byte, error) {
    return p.photo.Get()
}

func (p *Person) BuyCar(car *Car) {
    p.cars.Set(car)
}

func (p *Person) SellCar(carID uuid.UUID) {
    p.cars.Remove(carID)
}

// Get delta for persistence
type PersonDelta struct {
    Photo *delta.Change[[]byte]
    Cars  delta.Changes[*Car, uuid.UUID]
}

func (p *Person) Delta() *PersonDelta {
    return &PersonDelta{
        Photo: p.photo.Change(),
        Cars:  p.cars.Changes(),
    }
}
```

### Repository Pattern

```go
func (r *Repository) GetByID(id uuid.UUID) (*Person, error) {
    record, exists := r.people[id]
    if !exists {
        return nil, fmt.Errorf("person not found")
    }
    
    // Create lazy loaders for expensive data
    photoLazy := delta.NewLazy(func() ([]byte, error) {
        return record.photo, nil
    })
    
    // Both loaders receive the person ID
    carsLazy := delta.NewLazySlice(id, r.loadCars, r.loadCar)
    
    return HydratePerson(id, record.version, record.name, record.age, photoLazy, carsLazy), nil
}

func (r *Repository) Update(person *Person) error {
    // Optimistic locking check
    record := r.people[person.ID()]
    if record.version != person.Version() {
        return fmt.Errorf("concurrency conflict")
    }
    record.version++
    
    // Always save certain fields
    record.name = person.Name()
    record.age = person.Age()
    
    // Persist only changes
    delta := person.Delta()
    if delta.Photo != nil {
        record.photo = delta.Photo.Value
    }
    if delta.Cars.Reset {
        r.deleteAllCarsForOwner(person.ID())
    }
    for change := range delta.Cars.Items {
        r.persistCarChange(person.ID(), change)
    }
    
    return nil
}
```

## Best Practices

### ✅ Recommended Patterns

#### Aggregates: use lazy fields for expensive operations (photos, large collections)

Keep cheap columns as plain fields, and make only the expensive ones lazy.

```go
type Person struct {
    id    uuid.UUID
    name  string                              // cheap: plain field
    age   int                                 // cheap: plain field
    photo *delta.LazyScalar[[]byte]           // large blob: lazy
    cars  *delta.LazySlice[*Car, uuid.UUID]   // collection: lazy
}
```

#### DTOs: resolve all lazy fields eagerly for data transfer

A DTO holds plain values only, so whoever receives it never triggers a load or handles a loading error.

```go
type PersonDTO struct {
    ID    uuid.UUID
    Name  string
    Photo []byte   // not *delta.LazyScalar[[]byte]
    Cars  []CarDTO // not *delta.LazySlice[*Car, uuid.UUID]
}

type CarDTO struct {
    ID   uuid.UUID
    Make string
}
```

#### Repository Create: eagerly instantiate all lazy fields with `New` and `NewSlice`

A new aggregate has nothing to load, so its constructor should not need a loader.

```go
func NewPerson(name string, age int, photo []byte, cars []*Car) *Person {
    return &Person{
        id:    uuid.New(),
        name:  name,
        age:   age,
        photo: &delta.New(photo).LazyScalar,
        cars:  &delta.NewSlice(cars).LazySlice,
    }
}
```

Values passed to `New` and `NewSlice` are not tracked as changes. `Create` must therefore save the full state, not the delta:

```go
func (r *Repository) Create(p *Person) error {
    photo, err := p.Photo()
    if err != nil {
        return fmt.Errorf("getting photo: %w", err)
    }
    cars, err := p.Cars()
    if err != nil {
        return fmt.Errorf("getting cars: %w", err)
    }
    return r.insertPerson(p, photo, cars)
}
```

#### Repository Update: use delta tracking for efficient persistence

Write only what changed. Fields that were never modified are neither loaded nor saved.

```go
func (r *Repository) Update(p *Person) error {
    changes := p.Delta()

    if changes.Photo != nil {
        if err := r.savePhoto(p.ID(), changes.Photo.Value); err != nil {
            return err
        }
    }

    if changes.Cars.Reset { // Clear or SetAll was called
        if err := r.deleteAllCars(p.ID()); err != nil {
            return err
        }
    }
    for change := range changes.Cars.Items {
        var err error
        switch change.Status {
        case delta.Added, delta.Modified:
            err = r.upsertCar(p.ID(), change.Value)
        case delta.Removed:
            err = r.deleteCar(change.ID) // change.Value is not set for removed items
        }
        if err != nil {
            return err
        }
    }
    return nil
}
```

> Prefer an upsert for `Added`: calling `Set` with an item that exists in storage but has not been loaded also reports `Added`.

#### Repository Queries: return DTOs with resolved data

For read-only use cases, fetch everything up front and skip the aggregate.

```go
func (r *Repository) FindPerson(id uuid.UUID) (*PersonDTO, error) {
    row, err := r.queryPersonWithPhoto(id)
    if err != nil {
        return nil, err
    }
    cars, err := r.queryCars(id)
    if err != nil {
        return nil, err
    }
    return &PersonDTO{ID: id, Name: row.Name, Photo: row.Photo, Cars: cars}, nil
}
```

### ❌ Anti-patterns

#### Don't access lazy fields in tight loops without caching

Each `Get(id)` for an item that is not yet loaded calls the loader, giving one query per iteration (N+1).

```go
// ❌ One query per car
for _, id := range carIDs {
    car, err := cars.Get(id)
    if err != nil {
        return err
    }
    process(car)
}
```

```go
// ✅ One query: GetAll caches the items, so later Get calls are served from memory
if _, err := cars.GetAll(); err != nil {
    return err
}
for _, id := range carIDs {
    car, err := cars.Get(id)
    if err != nil {
        return err
    }
    process(car)
}
```

If you need only a few items from a very large collection, individual `Get` calls may still be cheaper.

#### Don't use lazy loading for small, frequently accessed data

It adds an extra query and an error path to data that could have come with the main row.

```go
// ❌ A separate load for a short string that is almost always needed
type Person struct {
    id   uuid.UUID
    name *delta.LazyScalar[string]
}
```

```go
// ✅ Plain field, loaded with the aggregate
type Person struct {
    id   uuid.UUID
    name string
}
```

To track changes on a small value without lazy loading, use `*delta.Scalar[T]`, created with `delta.New`. Its `Get` returns no error.

#### Don't forget to handle errors from lazy loading operations

The first access can fail like any other I/O. On failure, `Get` returns the zero value, which is easy to mistake for real data.

```go
// ❌ A database failure looks like "this person has no photo"
data, _ := photo.Get()
render(data)
```

```go
// ✅ Propagate the error
data, err := photo.Get()
if err != nil {
    return fmt.Errorf("loading photo: %w", err)
}
render(data)
```

For slices, distinguish a missing item from a failed load:

```go
car, err := cars.Get(carID)
if errors.Is(err, delta.ErrNotFound) {
    return fmt.Errorf("car %s does not belong to this person", carID)
}
if err != nil {
    return fmt.Errorf("loading car: %w", err)
}
process(car)
```

## Change Tracking States

| Status | Description |
|--------|-------------|
| `Unchanged` | Item exists and hasn't been modified |
| `Added` | Item added to the collection. If the items were not loaded, it may already exist in storage, so use an upsert |
| `Modified` | Item known to exist in storage has been updated |
| `Removed` | Item marked for deletion. If it was not loaded, it may not exist in storage, so deleting a missing item must not fail |
| `Absent` | Item was requested but not found. Internal, never reported by `Changes()` |

## Installation

```bash
go get github.com/quintans/delta
```

## Requirements

- Go 1.25.1 or higher
- Compatible with modern Go features (generics, iterators)

## Dependencies

- `github.com/google/uuid` - UUID generation and handling
- `github.com/quintans/ds` - Data structures (linkedmap for ordered collections)

## Examples

See the [example](./example) directory for a complete working example demonstrating:
- Person aggregate with lazy photo and cars collection
- Car entity with its own delta tracking (nested aggregates)
- Repository pattern with optimistic locking and delta persistence
- CRUD operations with efficient change tracking
- Lazy loading of expensive data (photos, collections)

Run the example:
```bash
cd example
go run main.go
```