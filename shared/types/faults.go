package types

// DeviceID identifies a physical or logical device in the fault system.
type DeviceID string

const (
	DevicePrinter51 DeviceID = "Printer51"
	DevicePrinter52 DeviceID = "Printer52"
	DeviceRobot     DeviceID = "Robot"
	DeviceM2Scanner DeviceID = "M2Scanner"
	DeviceIPC       DeviceID = "IPC"
	DevicePLCM1     DeviceID = "PLCM1"
	DevicePLCM2     DeviceID = "PLCM2"
)

// FaultCode is a unique identifier for a specific fault condition.
type FaultCode string

// FaultDef defines a single fault code: its owning device, machine-readable
// code, and human-readable description.
type FaultDef struct {
	Device      DeviceID  `json:"device"`
	Code        FaultCode `json:"code"`
	Description string    `json:"description"`
}

// FaultState is the live state of one device's fault in the engine.
type FaultState struct {
	Device      DeviceID  `json:"device"`
	Code        FaultCode `json:"code"`
	Description string    `json:"description"`
	Active      bool      `json:"active"`
}

// FaultRegistry is the complete list of all defined fault codes.
var FaultRegistry = []FaultDef{
	// Printer 51
	{Device: DevicePrinter51, Code: "F001", Description: "Printer 51 connection error"},
	{Device: DevicePrinter51, Code: "F002", Description: "Printer 51 print issue"},
	{Device: DevicePrinter51, Code: "F003", Description: "Printer 51 no data"},
	{Device: DevicePrinter51, Code: "F004", Description: "Printer 51 no label"},
	{Device: DevicePrinter51, Code: "F999", Description: "Printer 51 unknown fault"},

	// Printer 52
	{Device: DevicePrinter52, Code: "F001", Description: "Printer 52 connection error"},
	{Device: DevicePrinter52, Code: "F002", Description: "Printer 52 print issue"},
	{Device: DevicePrinter52, Code: "F003", Description: "Printer 52 no data"},
	{Device: DevicePrinter52, Code: "F004", Description: "Printer 52 no label"},
	{Device: DevicePrinter52, Code: "F999", Description: "Printer 52 unknown fault"},

	// Robot
	{Device: DeviceRobot, Code: "F101", Description: "Robot connection error"},
	{Device: DeviceRobot, Code: "F102", Description: "Robot pick failed"},
	{Device: DeviceRobot, Code: "F103", Description: "Robot paste failed"},
	{Device: DeviceRobot, Code: "F999", Description: "Robot unknown fault"},

	// M2 Scanner
	{Device: DeviceM2Scanner, Code: "F201", Description: "M2 scanner connection error"},
	{Device: DeviceM2Scanner, Code: "F202", Description: "M2 scanner scan failed"},
	{Device: DeviceM2Scanner, Code: "F999", Description: "M2 scanner unknown fault"},

	// IPC
	{Device: DeviceIPC, Code: "F301", Description: "IPC connection error"},
	{Device: DeviceIPC, Code: "F302", Description: "IPC data error"},
	{Device: DeviceIPC, Code: "F303", Description: "IPC logic error"},
	{Device: DeviceIPC, Code: "F999", Description: "IPC unknown fault"},

	// PLC M1
	{Device: DevicePLCM1, Code: "F401", Description: "PLC M1 connection error"},
	{Device: DevicePLCM1, Code: "F999", Description: "PLC M1 unknown fault"},

	// PLC M2
	{Device: DevicePLCM2, Code: "F501", Description: "PLC M2 connection error"},
	{Device: DevicePLCM2, Code: "F999", Description: "PLC M2 unknown fault"},
}

// FaultDefByDevice returns all fault definitions for a given device.
func FaultDefByDevice(device DeviceID) []FaultDef {
	var result []FaultDef
	for _, f := range FaultRegistry {
		if f.Device == device {
			result = append(result, f)
		}
	}
	return result
}

// FindFaultDef looks up a fault definition by device and code.
func FindFaultDef(device DeviceID, code FaultCode) *FaultDef {
	for _, f := range FaultRegistry {
		if f.Device == device && f.Code == code {
			return &FaultDef{Device: f.Device, Code: f.Code, Description: f.Description}
		}
	}
	return nil
}

// AllDeviceIDs returns all defined device IDs in display order.
func AllDeviceIDs() []DeviceID {
	return []DeviceID{
		DevicePrinter51,
		DevicePrinter52,
		DeviceRobot,
		DeviceM2Scanner,
		DeviceIPC,
		DevicePLCM1,
		DevicePLCM2,
	}
}
