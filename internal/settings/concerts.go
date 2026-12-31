package settings

import (
	"errors"
	"fmt"

	"gopkg.in/yaml.v3"

	"kontor/internal/model"
)

const (
	defaultRadiusKm = 100
	// farthestKm is half around the earth: everywhere.
	farthestKm = 20000
)

// Concerts is where concerts are looked for (#378). The place stays here: no
// service is asked with it, and no error or report names it.
type Concerts struct {
	Latitude  *Degrees `yaml:"latitude"`
	Longitude *Degrees `yaml:"longitude"`
	// Radius is how far from there a concert is shown, in km; 0: the default.
	Radius float64 `yaml:"radius_km,omitempty"`
}

// Degrees is half of a place. A value that is no number is not quoted in the
// error, which the log gets.
type Degrees float64

// UnmarshalYAML reads a number.
func (d *Degrees) UnmarshalYAML(node *yaml.Node) error {
	var value float64
	if node.Decode(&value) != nil {
		return fmt.Errorf("line %d: a coordinate is a number, e.g. 50.5", node.Line)
	}
	*d = Degrees(value)
	return nil
}

// Home is the place; only for Concerts that passed the check.
func (c Concerts) Home() model.Point {
	return model.Point{Lat: float64(*c.Latitude), Lon: float64(*c.Longitude)}
}

// RadiusKm is how far a concert may be.
func (c Concerts) RadiusKm() float64 {
	if c.Radius == 0 {
		return defaultRadiusKm
	}
	return c.Radius
}

func (c *Concerts) check() error {
	if c == nil {
		return nil
	}
	if c.Latitude == nil || c.Longitude == nil {
		return errors.New("concerts: needs latitude and longitude")
	}
	// Written so that "not a number" fails too.
	within := func(value, most float64) bool { return value >= -most && value <= most }
	switch {
	case !within(float64(*c.Latitude), 90):
		return errors.New("concerts: latitude: from -90 to 90")
	case !within(float64(*c.Longitude), 180):
		return errors.New("concerts: longitude: from -180 to 180")
	case !(c.Radius >= 0 && c.Radius <= farthestKm):
		return fmt.Errorf("concerts: radius_km: from 1 to %d", farthestKm)
	}
	return nil
}
