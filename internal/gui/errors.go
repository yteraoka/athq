package gui

import "strings"

// explain adds what to do about the errors a desktop user is most likely to
// meet, which the AWS SDK words for programmers: expired SSO sessions and
// missing credentials. A window opened from a file manager also does not see
// the shell's AWS_PROFILE, which is often why credentials are missing.
func explain(err error, profile string) string {
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "sso") &&
		(strings.Contains(lower, "expired") || strings.Contains(lower, "refresh") || strings.Contains(lower, "token")):
		cmd := "aws sso login"
		if profile != "" {
			cmd += " --profile " + profile
		}
		msg += "\n\nThe SSO session has probably expired. Run `" + cmd + "` and reload the catalog (File › Settings, or ctrl+R)."
	case strings.Contains(lower, "failed to retrieve credentials") ||
		strings.Contains(lower, "no valid providers in chain") ||
		strings.Contains(lower, "no ec2 imds role found"):
		msg += "\n\nNo AWS credentials were found. Choose a profile in File › Settings: " +
			"a window opened from the desktop does not see the AWS_PROFILE of your shell."
	case strings.Contains(lower, "failed to get shared config profile"):
		msg += "\n\nThe profile is not in ~/.aws/config. Choose another one in File › Settings."
	}
	return msg
}
