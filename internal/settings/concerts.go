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
	Latitude  *float64 `yaml:"latitude"`
	Longitude *float64 `yaml:"longitude"`
	// Radius is how far from there a concert is shown, in km; 0: the default.
	Radius float64 `yaml:"radius_km,omitempty"`
}

// UnmarshalYAML reads the section itself: the decoder's errors quote what they
// cannot take, which here may be the place, and the log gets them.
func (c *Concerts) UnmarshalYAML(node *yaml.Node) error {
	wrong := func(at *yaml.Node, paths ...string) error {
		return fault(faultPlace, fmt.Errorf("line %d: concerts: expects latitude, longitude and radius_km, each once and a number", at.Line), paths...)
	}
	if node.Kind != yaml.MappingNode {
		return wrong(node, "concerts.latitude", "concerts.longitude")
	}
	fields := map[string]any{"latitude": &c.Latitude, "longitude": &c.Longitude, "radius_km": &c.Radius}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		into, ok := fields[key.Value]
		if !ok || value.Decode(into) != nil {
			return wrong(key, "concerts."+key.Value)
		}
		delete(fields, key.Value)
	}
	return nil
}

// Home is the place; only for Concerts that passed the check.
func (c Concerts) Home() model.Point {
	return model.Point{Lat: *c.Latitude, Lon: *c.Longitude}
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
		return fault(faultPlace, errors.New("concerts: needs latitude and longitude"), "concerts.latitude", "concerts.longitude")
	}
	// Written so that "not a number" fails too.
	within := func(value, most float64) bool { return value >= -most && value <= most }
	switch {
	case !within(*c.Latitude, 90):
		return fault(faultLatitude, errors.New("concerts: latitude: from -90 to 90"), "concerts.latitude")
	case !within(*c.Longitude, 180):
		return fault(faultLongitude, errors.New("concerts: longitude: from -180 to 180"), "concerts.longitude")
	case !(c.Radius >= 0 && c.Radius <= farthestKm):
		return fault(faultRadius, fmt.Errorf("concerts: radius_km: from 1 to %d", farthestKm), radiusPath)
	}
	return nil
}
