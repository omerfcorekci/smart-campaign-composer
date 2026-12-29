package main

import (
	"strings"
	"testing"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/servertest"
)

func TestProviderSaysThatItIsAMock(t *testing.T) {
	url := servertest.Start(t, run)
	if status, body := servertest.Get(t, url+"/identity"); status != 200 || !strings.Contains(body, "mock-provider") {
		t.Errorf("got %d %s", status, body)
	}
}
