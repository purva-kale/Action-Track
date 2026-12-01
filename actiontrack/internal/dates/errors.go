package dates

import "fmt"

func errAsOf(value string, err error) error {
	return fmt.Errorf("invalid --as-of value %q (want YYYY-MM-DD): %w", value, err)
}
