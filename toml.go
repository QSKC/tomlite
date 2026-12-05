package tomlite

import (
	"io"
	"os"
)

// Marshal is defined in encoder.go
// Unmarshal is defined in decoder.go

// MarshalIndent is a synonym for Marshal; TOML is inherently indented.
func MarshalIndent(v any, _, _ string) ([]byte, error) { return Marshal(v) }

// NewEncoder returns an Encoder writing to w.
func NewEncoder(w io.Writer) *Encoder { return &Encoder{w: w} }

type Encoder struct{ w io.Writer }

func (e *Encoder) Encode(v any) error {
	b, err := Marshal(v)
	if err != nil {
		return err
	}
	_, err = e.w.Write(b)
	return err
}

// NewDecoder returns a Decoder reading from r.
func NewDecoder(r io.Reader) *Decoder { return &Decoder{r: r} }

type Decoder struct{ r io.Reader }

func (d *Decoder) Decode(v any) error {
	data, err := io.ReadAll(d.r)
	if err != nil {
		return err
	}
	return Unmarshal(data, v)
}

// UnmarshalFile is a convenience for reading a file.
func UnmarshalFile(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return Unmarshal(data, v)
}