package emailin_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/emailin"
)

var now = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

func pw(s string) *string { return &s }

func valid() emailin.Input {
	return emailin.Input{Enabled: true, Host: " imap.example.com ", Port: 993, Security: emailin.SecurityTLS,
		Username: " docs@example.com ", Password: pw("secret")}.Normalized()
}

func TestInput_NormalizedFillsTheFolder(t *testing.T) {
	in := valid()
	assert.Equal(t, "imap.example.com", in.Host)
	assert.Equal(t, "docs@example.com", in.Username)
	assert.Equal(t, emailin.DefaultFolder, in.Folder)
	assert.NoError(t, in.Validate(false))
}

func TestInput_Validate(t *testing.T) {
	cases := map[string]struct {
		change      func(*emailin.Input)
		hasPassword bool
		want        error
	}{
		"no host":              {func(i *emailin.Input) { i.Host = "" }, false, emailin.ErrHostRequired},
		"host with a path":     {func(i *emailin.Input) { i.Host = "imap.example.com/x" }, false, emailin.ErrHostRequired},
		"port zero":            {func(i *emailin.Input) { i.Port = 0 }, false, emailin.ErrInvalidPort},
		"port too big":         {func(i *emailin.Input) { i.Port = 70000 }, false, emailin.ErrInvalidPort},
		"security":             {func(i *emailin.Input) { i.Security = "ssl" }, false, emailin.ErrInvalidSecurity},
		"no user":              {func(i *emailin.Input) { i.Username = "" }, false, emailin.ErrUsernameRequired},
		"no password at all":   {func(i *emailin.Input) { i.Password = nil }, false, emailin.ErrPasswordRequired},
		"empty password":       {func(i *emailin.Input) { i.Password = pw("") }, true, emailin.ErrPasswordRequired},
		"keeps the stored one": {func(i *emailin.Input) { i.Password = nil }, true, nil},
		"processed is inbox":   {func(i *emailin.Input) { i.ProcessedFolder = "inbox" }, false, emailin.ErrInvalidFolder},
		"folder two lines":     {func(i *emailin.Input) { i.Folder = "a\nb" }, false, emailin.ErrInvalidFolder},
		"processed folder":     {func(i *emailin.Input) { i.ProcessedFolder = "Done" }, false, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			in := valid()
			tc.change(&in)
			err := in.Validate(tc.hasPassword)
			if tc.want == nil {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, tc.want)
			}
		})
	}
}

func TestMailbox_ApplyKeepsThePasswordAndClearsFailures(t *testing.T) {
	m := emailin.Mailbox{PasswordEncrypted: "old", Failures: 3, LastErrorCode: "X"}
	in := valid()
	in.Password = nil
	m.Apply(in, "", now)
	assert.Equal(t, "old", m.PasswordEncrypted)
	assert.Zero(t, m.Failures)
	assert.Empty(t, m.LastErrorCode)
	assert.Equal(t, now, m.CreatedAt)

	m.Apply(valid(), "new", now)
	assert.Equal(t, "new", m.PasswordEncrypted)
}

func TestMailbox_BacksOffAfterFailures(t *testing.T) {
	m := emailin.Mailbox{Enabled: true}
	assert.True(t, m.Due(now))

	assert.True(t, m.Failed(now, "EMAIL_IN_LOGIN_FAILED"), "the first failure is told")
	assert.Equal(t, now.Add(5*time.Minute), *m.NextAttemptAt)
	assert.False(t, m.Due(now.Add(4*time.Minute)))
	assert.True(t, m.Due(now.Add(5*time.Minute)))

	assert.False(t, m.Failed(now, "EMAIL_IN_LOGIN_FAILED"), "later ones are not")
	assert.Equal(t, now.Add(10*time.Minute), *m.NextAttemptAt)
	for i := 0; i < 20; i++ {
		m.Failed(now, "X")
	}
	assert.Equal(t, now.Add(6*time.Hour), *m.NextAttemptAt, "never longer than six hours")

	m.Succeeded(now)
	assert.Zero(t, m.Failures)
	assert.Nil(t, m.NextAttemptAt)
	assert.Equal(t, now, *m.LastCheckedAt)
}

func TestMailbox_OffIsNeverDue(t *testing.T) {
	assert.False(t, emailin.Mailbox{}.Due(now))
}

func TestKey(t *testing.T) {
	a := emailin.Key("<ABC@example.com>", []byte("x"))
	assert.Equal(t, a, emailin.Key(" abc@example.com ", []byte("other")), "the Message-ID decides")
	assert.Len(t, a, 64)
	assert.NotEqual(t, emailin.Key("", []byte("x")), emailin.Key("", []byte("y")), "without one the mail does")
	assert.NotContains(t, a, "example")
}
