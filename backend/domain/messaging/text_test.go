package messaging_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/messaging"
)

func TestTextHTML(t *testing.T) {
	assert.Equal(t, "<p>Hello &lt;Jan&gt;,</p><p>Pay &amp; go.<br>Thanks</p>",
		messaging.TextHTML(" Hello <Jan>,\r\n\r\n\r\nPay & go.\nThanks \n"))
	assert.Equal(t, "", messaging.TextHTML("  \n "))
}
