package customers

import "fmt"

// CheckFXSettingsVersions is the adapter contract test of FXSettings.SaveFX: the versions it returned for successive committed changes of one workspace must
// be positive and strictly increasing (never repeated, never going back).
func CheckFXSettingsVersions(versions []int) error {
	prev := 0
	for i, v := range versions {
		if v <= prev {
			return fmt.Errorf("customers: settings version %d at change %d does not exceed %d", v, i, prev)
		}
		prev = v
	}
	return nil
}
