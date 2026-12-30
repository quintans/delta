package repository

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/quintans/delta/example/domain"
)

// setup creates two people, where only the first one owns a car.
func setup(t *testing.T) (r *Repository, ownerID, otherID, carID uuid.UUID) {
	t.Helper()

	r = NewRepository()
	owner := domain.NewPerson("Owner", 30, nil)
	car := domain.NewCar("bmw", 100)
	owner.BuyCar(car)
	require.NoError(t, r.Create(owner))

	other := domain.NewPerson("Other", 40, nil)
	require.NoError(t, r.Create(other))

	return r, owner.ID(), other.ID(), car.ID()
}

func TestUpdate_RemovesOwnCar(t *testing.T) {
	r, ownerID, _, carID := setup(t)

	owner, err := r.GetByID(ownerID)
	require.NoError(t, err)
	owner.SellCar(carID)
	require.NoError(t, r.Update(owner))

	assert.NotContains(t, r.cars, carID)
}

func TestUpdate_DoesNotRemoveCarOfAnotherPerson(t *testing.T) {
	r, _, otherID, carID := setup(t)

	other, err := r.GetByID(otherID)
	require.NoError(t, err)
	other.SellCar(carID)
	require.NoError(t, r.Update(other))

	assert.Contains(t, r.cars, carID)
}

func TestSaveCar_DoesNotUpdateCarOfAnotherPerson(t *testing.T) {
	r, ownerID, otherID, carID := setup(t)
	car := domain.HydrateCar(carID, "changed", 100)

	require.Error(t, r.saveCar(otherID, car, false))
	assert.Equal(t, "bmw", r.cars[carID].make)

	require.NoError(t, r.saveCar(ownerID, car, false))
	assert.Equal(t, "changed", r.cars[carID].make)
}
