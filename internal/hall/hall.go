package hall

import (
	"fmt"
	"strings"
)

// HallConfig defines the static configuration of a hall.
// In a real system this would come from a database.
type HallConfig struct {
	ID   string
	Name string
	Rows int // number of rows
	Cols int // seats per row
}

// halls is our static registry of all halls.
// We keep it simple: no database, just a map.
var halls = map[string]HallConfig{
	"hall-1": {ID: "hall-1", Name: "Rajkamal Hall", Rows: 5, Cols: 8},
	"hall-2": {ID: "hall-2", Name: "Galaxy Hall", Rows: 6, Cols: 10},
	"hall-3": {ID: "hall-3", Name: "Inox Hall", Rows: 4, Cols: 6},
}

// GetHall returns the config for a hall, and a bool indicating if it exists.
func GetHall(hallID string) (HallConfig, bool) {
	h, ok := halls[hallID]
	return h, ok
}

// ListHalls returns all hall configs.
func ListHalls() []HallConfig {
	list := make([]HallConfig, 0, len(halls))
	for _, h := range halls {
		list = append(list, h)
	}
	return list
}

// GenerateSeatIDs produces all seat IDs for a hall in row-major order.
// Rows are labeled A, B, C... Columns are 1, 2, 3...
// So a 3-row, 4-col hall gives: A1 A2 A3 A4 B1 B2 ... C4
func GenerateSeatIDs(h HallConfig) []string {
	seats := make([]string, 0, h.Rows*h.Cols)
	for row := 0; row < h.Rows; row++ {
		// Convert row index to letter: 0 → A, 1 → B, etc.
		rowLabel := string(rune('A' + row))
		for col := 1; col <= h.Cols; col++ {
			seats = append(seats, fmt.Sprintf("%s%d", rowLabel, col))
		}
	}
	return seats
}

// ValidateSeatID checks if a given seatID belongs to a hall.
// We re-generate and check — simple and safe.
func ValidateSeatID(h HallConfig, seatID string) bool {
	// Seat IDs are like "A5" — row letter + column number
	if len(seatID) < 2 {
		return false
	}
	rowChar := strings.ToUpper(string(seatID[0]))
	rowIndex := int(rowChar[0] - 'A')
	if rowIndex < 0 || rowIndex >= h.Rows {
		return false
	}
	colNum := 0
	fmt.Sscanf(seatID[1:], "%d", &colNum)
	return colNum >= 1 && colNum <= h.Cols
}