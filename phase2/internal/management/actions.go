package management

import (
	"errors"
	"os/exec"
)

type Action string

const ActionReboot Action = "reboot"

type ActionResult struct {
	Action  Action `json:"action"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

// ExecuteAction is intentionally an allowlist. There is no generic command
// or shell path in the management API.
func ExecuteAction(action Action) ActionResult {
	if action != ActionReboot {
		return ActionResult{Action: action, Status: "failed", Message: "action is not allowed"}
	}
	if err := exec.Command("systemctl", "reboot").Run(); err != nil {
		return ActionResult{Action: action, Status: "failed", Message: "reboot could not be requested"}
	}
	return ActionResult{Action: action, Status: "acknowledged", Message: "reboot request acknowledged"}
}

func ValidateAction(action Action) error {
	if action != ActionReboot {
		return errors.New("unsupported device action")
	}
	return nil
}
