package config

// DefaultDoctorSystemDriveMarginBytes is the free space mw doctor's windows-state
// check holds a WSL host's system drive (C:) to when the [doctor] table says
// nothing: 15 GB. It is the same 15_000_000_000 doctor.DefaultSystemDriveMarginBytes
// reads as.
const DefaultDoctorSystemDriveMarginBytes int64 = 15_000_000_000

// DoctorSystemDriveMarginBytes reports the free bytes a WSL host's system drive
// must keep, where WSL's swap files and crash dumps land: the `[doctor]` table's
// `system_drive_margin_bytes` key of ~/.config/mw/config.toml, and
// DefaultDoctorSystemDriveMarginBytes when the table says nothing.
func DoctorSystemDriveMarginBytes() (int64, error) {
	return doctorByteSetting("system_drive_margin_bytes", DefaultDoctorSystemDriveMarginBytes)
}
