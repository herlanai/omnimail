package mailcli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/herlanai/omnimail/internal/service"
)

const usage = `OmniMail — send mail using an account configured in the desktop app

  omnimail accounts
  omnimail draft --from ADDRESS [message options]
  omnimail send --from ADDRESS --to ADDRESS --subject TEXT [message options] (--dry-run | --confirm)
  omnimail draft --json
  omnimail send --json (--dry-run | --confirm)

Message options
  --to, --cc, --bcc ADDRESS   Repeat or use comma-separated addresses.
  --subject TEXT              Required for sending.
  --body TEXT                 Plain text, up to 256 KiB.
  --body-file PATH            Read UTF-8 text from a file or - for stdin.
  --attach PATH               Repeat for up to 20 files, 5 MiB total.

Use --json instead of message options to read one object from stdin.
  {"from":"me@example.org","to":"you@example.org","subject":"Hello","body":"Hi!"}
Optional fields are cc, bcc and attachments (an array of file paths).
Prefer stdin for private text. Never pass passwords or API keys.

--dry-run validates locally without saving or sending mail.
--confirm submits immediately. Use only when the user authorized this message.
Each invocation returns one JSON result. Only "submitted" means SMTP accepted
the message. "simulated" is local demo mail. Never retry "unknown" automatically.
Exit codes: 0 success, 1 operation failed, 2 usage or confirmation, 3 unknown.
`

func Run(ctx context.Context, dir string, args []string, stdin io.Reader, stdout io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" ||
		(len(args) == 2 && (args[1] == "--help" || args[1] == "-h")) {
		io.WriteString(stdout, usage)
		return 0
	}
	r, err := Parse(args, stdin)
	var result Result
	if err != nil {
		result = Result{Status: "invalid_input", Error: err.Error()}
	} else if result = r.authorize(); result.OK {
		result = dispatch(ctx, dir, r)
	}
	if err := json.NewEncoder(stdout).Encode(result); err != nil {
		return 3
	}
	return result.ExitCode()
}

func dispatch(ctx context.Context, dir string, r Request) Result {
	unavailable := Result{Status: "unavailable", Error: "Cannot open the OmniMail workspace."}
	if !Supported || dir == "" {
		return unavailable
	}
	session, err := Acquire(dir)
	if errors.Is(err, ErrBusy) {
		result, err := Call(ctx, dir, r)
		if errors.Is(err, ErrUnavailable) {
			return Result{Status: "busy", Error: "Workspace busy. This command was not submitted."}
		}
		if err != nil || result.Status == "" {
			return unknownResult()
		}
		return result
	}
	if err != nil {
		return unavailable
	}
	defer session.Close()
	s, err := service.New(dir, true)
	if err != nil {
		return unavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	return Execute(ctx, s, r)
}
