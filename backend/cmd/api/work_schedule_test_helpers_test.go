package main

func allDaysOpenTestSettings() settings {
	week := defaultWorkWeek()
	for i := range week {
		week[i].Open = true
		if i >= 5 {
			week[i].Breaks = []weeklyBreak{{ID: "lunch", Name: "Обед", Start: "13:00", End: "14:00"}}
		}
	}
	return settings{TimeStepMinutes: 10, WorkWeek: week}
}
