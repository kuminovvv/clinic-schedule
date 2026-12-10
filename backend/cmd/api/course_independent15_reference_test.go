package main

import (
	"fmt"
	"math/rand"
	"testing"
	"time"
)

// Fifteen distinct workloads, frozen before optimizer evaluation. Seeds and
// pressure counts are input-generation parameters, never solver parameters.
var independent15Specs = [...]planted15Spec{
	{name: "Короткие интенсивные курсы", patients: 8, days: 12, kinds: 7, rooms: 3, daily: 4, stagger: true, short: true},
	{name: "Разные сроки и подготовка", patients: 11, days: 22, kinds: 8, rooms: 4, daily: 4, stagger: true, absent: true, prep: true, mixed: true},
	{name: "Длительные процедуры", patients: 15, days: 19, kinds: 11, rooms: 5, daily: 4, external: true, mixed: true},
	{name: "Альтернативные предпосылки", patients: 9, days: 30, kinds: 10, rooms: 3, daily: 4, prep: true, alternatives: true, absent: true},
	{name: "Разные даты и кабинеты", patients: 16, days: 32, kinds: 12, rooms: 6, daily: 3, stagger: true, external: true, mixed: true},
	{name: "Защищённая ручная запись", patients: 10, days: 17, kinds: 8, rooms: 4, daily: 4, stagger: true, protected: true, absent: true},
	{name: "Узкие рабочие окна", patients: 13, days: 26, kinds: 9, rooms: 4, daily: 4, short: true, external: true, prep: true},
	{name: "Курс с дополнительными процедурами", patients: 12, days: 23, kinds: 11, rooms: 5, daily: 4, optional: true, mixed: true, absent: true},
	{name: "Длительный курс с подготовкой", patients: 17, days: 39, kinds: 13, rooms: 5, daily: 4, prep: true, alternatives: true, stagger: true, mixed: true},
	{name: "Дефицит времени кабинетов", patients: 14, days: 20, kinds: 10, rooms: 3, daily: 4, short: true, mixed: true, absent: true},
	{name: "Плотный курс с ручной записью", patients: 14, days: 31, kinds: 12, rooms: 4, daily: 3, protected: true, external: true, stagger: true},
	{name: "Большая группа с разными назначениями", patients: 20, days: 35, kinds: 14, rooms: 6, daily: 4, prep: true, alternatives: true, absent: true, mixed: true},
	{name: "Много кабинетов, короткие интервалы", patients: 10, days: 16, kinds: 12, rooms: 7, daily: 5, short: true, stagger: true, external: true},
	{name: "Подготовка и ручная запись", patients: 12, days: 28, kinds: 10, rooms: 5, daily: 4, prep: true, protected: true, optional: true, mixed: true},
	{name: "Длинный неоднородный курс", patients: 18, days: 42, kinds: 14, rooms: 5, daily: 4, prep: true, alternatives: true, absent: true, external: true, short: true, mixed: true, stagger: true, optional: true},
}

func makeIndependent15Case(index int) (planted15Case, error) {
	if index < 1 || index > len(independent15Specs) {
		return planted15Case{}, fmt.Errorf("invalid independent scenario %d", index)
	}
	rng := rand.New(rand.NewSource(int64(715003 + index*7919)))
	spec := independent15Specs[index-1]
	start := time.Date(2028, 1, 10, 0, 0, 0, 0, time.Local).AddDate(0, 0, 7*(index-1))
	c, err := makePlantedSpec(100+index, spec, start, rng)
	if err != nil {
		return c, err
	}
	// Pressure differs across workloads; it is constructed independently of
	// search success. Every reservation leaves all witness sessions intact.
	roomCount := 1 + (index*7)%min(4, spec.rooms)
	c, err = addReferencePressure(c, 100+index, rng.Intn(spec.rooms), roomCount)
	if err != nil {
		return c, err
	}
	c.name = fmt.Sprintf("Independent-%02d: %s", index, spec.name)
	return c, nil
}

func TestIndependent15WitnessValidity(t *testing.T) {
	for i := range independent15Specs {
		c, err := makeIndependent15Case(i + 1)
		if err != nil {
			t.Fatalf("independent-%02d: %v", i+1, err)
		}
		if c.witness.ScheduledCount+len(c.protected) != c.fullDemand || c.witness.UnscheduledCount != 0 {
			t.Fatalf("independent-%02d: missing full witness", i+1)
		}
		fmt.Printf("INDEPENDENT15_WITNESS case=%02d patients=%d days=%d demand=%d protected=%d busy=%d\n", i+1, c.patients, c.days, c.fullDemand, len(c.protected), c.busy)
	}
}
