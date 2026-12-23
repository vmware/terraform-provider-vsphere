// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package vsphere

import (
	"crypto/sha1" // #nosec G505 -- vCenter identifies certificates by their SHA-1 thumbprint.
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/vmware/govmomi/vapi/library"
	"github.com/vmware/terraform-provider-vsphere/vsphere/internal/helper/contentlibrary"
	"github.com/vmware/terraform-provider-vsphere/vsphere/internal/helper/testhelper"
)

func TestAccResourceVSphereContentLibrary_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			RunSweepers()
			testAccPreCheck(t)
		},
		Providers:    testAccProviders,
		CheckDestroy: testAccResourceVSphereContentLibraryCheckExists(false),
		Steps: []resource.TestStep{
			{
				Config: testAccResourceVSphereContentLibraryConfig(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(
						"vsphere_content_library.library", "id", regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$"),
					),
					resource.TestMatchResourceAttr(
						"vsphere_content_library.library", "description", regexp.MustCompile("Library Description"),
					),
					testAccResourceVSphereContentLibraryDescription(regexp.MustCompile("Library Description")),
					testAccResourceVSphereContentLibraryName(regexp.MustCompile("testacc_content_library")),
				),
			},
			{
				ResourceName:      "vsphere_content_library.library",
				ImportState:       true,
				ImportStateVerify: true,
				Config:            testAccResourceVSphereContentLibraryConfig(),
			},
		},
	})
}

func TestAccResourceVSphereContentLibrary_subscribed(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			RunSweepers()
			testAccPreCheck(t)
		},
		Providers:    testAccProviders,
		CheckDestroy: testAccResourceVSphereContentLibraryCheckExists(false),
		Steps: []resource.TestStep{
			{
				Config: testaccresourcevspherecontentlibraryconfigSubscribed(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(
						"vsphere_content_library.library", "id", regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$"),
					),
					resource.TestMatchResourceAttr(
						"vsphere_content_library.library", "description", regexp.MustCompile("Library Description"),
					),
					testAccResourceVSphereContentLibraryDescription(regexp.MustCompile("Library Description")),
					testAccResourceVSphereContentLibraryName(regexp.MustCompile("testacc_subscribed")),
				),
			},
		},
	})
}
func TestAccResourceVSphereContentLibrary_subscribedThumbprint(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testAccPreCheck(t)
	// The configuration is built before the test runs, so the thumbprint of
	// the vCenter, which publishes the library, is read here.
	thumbprint, err := testAccResourceVSphereContentLibraryServerThumbprint()
	if err != nil {
		t.Fatalf("error getting the vCenter thumbprint: %s", err)
	}
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
		},
		Providers:    testAccProviders,
		CheckDestroy: testAccResourceVSphereContentLibraryCheckExists(false),
		Steps: []resource.TestStep{
			{
				// The thumbprint is configured in lower case without colons and is
				// sent to, and stored by, the vCenter in the colon-separated form.
				Config: testAccResourceVSphereContentLibraryConfigSubscribedThumbprint(contentlibrary.NormalizeThumbprint(thumbprint)),
				Check: resource.ComposeTestCheckFunc(
					testAccResourceVSphereContentLibraryName(regexp.MustCompile("testacc_subscribed_thumbprint")),
					resource.TestCheckResourceAttr("vsphere_content_library.library", "subscription.0.ssl_thumbprint", thumbprint),
				),
			},
			{
				ResourceName:            "vsphere_content_library.library",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"subscription.0.password"},
			},
		},
	})
}

// testAccResourceVSphereContentLibraryServerThumbprint returns the SHA-1
// thumbprint of the certificate presented by VSPHERE_SERVER, in the
// colon-separated, upper case form stored by the vCenter.
func testAccResourceVSphereContentLibraryServerThumbprint() (string, error) {
	conn, err := tls.Dial("tcp", net.JoinHostPort(os.Getenv("VSPHERE_SERVER"), "443"), &tls.Config{
		InsecureSkipVerify: true, // #nosec G402 -- only the certificate's thumbprint is read.
	})
	if err != nil {
		return "", err
	}
	defer conn.Close()
	sum := sha1.Sum(conn.ConnectionState().PeerCertificates[0].Raw) // #nosec G401
	return contentlibrary.FormatThumbprint(hex.EncodeToString(sum[:])), nil
}

func testAccResourceVSphereContentLibraryConfigSubscribedThumbprint(thumbprint string) string {
	return fmt.Sprintf(`
%s

resource "vsphere_content_library" "library_published" {
  name            = "testacc_published_thumbprint"
  storage_backing = [data.vsphere_datastore.rootds1.id]
  publication {
    published = true
  }
}

resource "vsphere_content_library" "library" {
  name            = "testacc_subscribed_thumbprint"
  storage_backing = [data.vsphere_datastore.rootds1.id]
  subscription {
    subscription_url = vsphere_content_library.library_published.publication.0.publish_url
    ssl_thumbprint   = "%s"
  }
}
`, testhelper.CombineConfigs(testhelper.ConfigDataRootDC1(), testhelper.ConfigDataRootDS1()), thumbprint)
}

func TestAccResourceVSphereContentLibrary_authenticated(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			RunSweepers()
			testAccPreCheck(t)
		},
		Providers:    testAccProviders,
		CheckDestroy: testAccResourceVSphereContentLibraryCheckExists(false),
		Steps: []resource.TestStep{
			{
				Config: testaccresourcevspherecontentlibraryconfigAuthenticated(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(
						"vsphere_content_library.library", "id", regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$"),
					),
				),
			},
		},
	})
}

func testAccResourceVSphereContentLibraryDescription(expected *regexp.Regexp) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		library, err := testGetContentLibrary(s, "library")
		if err != nil {
			return err
		}
		if !expected.MatchString(*library.Description) {
			return fmt.Errorf("content Library description does not match. expected: %s, got %v", expected.String(), library.Description)
		}
		return nil
	}
}

func testAccResourceVSphereContentLibraryName(expected *regexp.Regexp) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		library, err := testGetContentLibrary(s, "library")
		if err != nil {
			return err
		}
		if !expected.MatchString(library.Name) {
			return fmt.Errorf("content Library name does not match. expected: %s, got %s", expected.String(), library.Name)
		}
		return nil
	}
}

func testaccresourcevspherecontentlibraryconfigBase() string {
	return testhelper.CombineConfigs(testhelper.ConfigDataRootDC1(), testhelper.ConfigDataRootHost3(), testhelper.ConfigDataRootDS1(), testhelper.ConfigDataRootHost2(), testhelper.ConfigDataRootComputeCluster1(), testhelper.ConfigResResourcePool1(), testhelper.ConfigDataRootPortGroup1())
}

func testaccresourcevspherecontentlibraryconfigAuthenticated() string {
	return fmt.Sprintf(`
%s

resource "vsphere_content_library" "library_published" {
  name            = "testacc_published"
  storage_backing = [data.vsphere_datastore.rootds1.id]
  description     = "Library Description"
  publication {
    authentication_method = "BASIC"
    username              = "vcsp"
    password              = "Password123!"
    published             = true
  }
}

resource "vsphere_content_library" "library" {
  name            = "testacc_subscribed"
  storage_backing = [data.vsphere_datastore.rootds1.id]
  description     = "Library Description"
  subscription {
    authentication_method = "BASIC"
    username              = "vcsp"
    password              = "Password123!"
    subscription_url      = vsphere_content_library.library_published.publication.0.publish_url
  }
}
`, testaccresourcevspherecontentlibraryconfigBase())
}
func testaccresourcevspherecontentlibraryconfigSubscribed() string {
	return fmt.Sprintf(`
%s

resource "vsphere_content_library" "library_published" {
  name            = "testacc_published"
  storage_backing = [data.vsphere_datastore.rootds1.id]
  description     = "Library Description"
  publication {
    published = true
  }
}

resource "vsphere_content_library" "library" {
  name            = "testacc_subscribed"
  storage_backing = [data.vsphere_datastore.rootds1.id]
  description     = "Library Description"
  subscription {
    subscription_url = vsphere_content_library.library_published.publication.0.publish_url
  }
}
`, testaccresourcevspherecontentlibraryconfigBase())
}

func testAccResourceVSphereContentLibraryConfig() string {
	return fmt.Sprintf(`
%s

resource "vsphere_content_library" "library" {
  name            = "testacc_content_library"
  storage_backing = [data.vsphere_datastore.rootds1.id]
  description     = "Library Description"
}
`, testaccresourcevspherecontentlibraryconfigBase())
}

func testAccResourceVSphereContentLibraryCheckExists(expected bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		_, err := testGetContentLibrary(s, "library")
		if err != nil {
			missingState, _ := regexp.MatchString("not found in state", err.Error())
			missingVSphere, _ := regexp.MatchString("404 Not Found", err.Error())
			if missingState && !expected || missingVSphere && !expected {
				// Expected missing
				return nil
			}
			return err
		}
		if !expected {
			return fmt.Errorf("expected Content Library to be missing")
		}
		return nil
	}
}

const testContentLibrarySubscriptionThumbprint = "AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD"

func testContentLibrarySubscriptionData(t *testing.T, subscription map[string]interface{}) *schema.ResourceData {
	raw := map[string]interface{}{
		"name":            "library",
		"storage_backing": []interface{}{"datastore-1"},
	}
	if subscription != nil {
		raw["subscription"] = []interface{}{subscription}
	}
	return schema.TestResourceDataRaw(t, resourceVSphereContentLibrary().Schema, raw)
}

func TestContentLibraryExpandSubscription(t *testing.T) {
	t.Run("no subscription", func(t *testing.T) {
		d := testContentLibrarySubscriptionData(t, nil)
		if actual := contentlibrary.ExpandSubscription(d); actual != nil {
			t.Fatalf("expected nil subscription, got %#v", actual)
		}
	})

	t.Run("ssl thumbprint is formatted", func(t *testing.T) {
		d := testContentLibrarySubscriptionData(t, map[string]interface{}{
			"subscription_url": "https://publisher.example.com/lib.json",
			"ssl_thumbprint":   "aabbccddeeff00112233445566778899aabbccdd",
		})
		actual := contentlibrary.ExpandSubscription(d)
		if actual.SslThumbprint != testContentLibrarySubscriptionThumbprint {
			t.Fatalf("expected ssl thumbprint %q, got %q", testContentLibrarySubscriptionThumbprint, actual.SslThumbprint)
		}
	})

	t.Run("ssl thumbprint", func(t *testing.T) {
		d := testContentLibrarySubscriptionData(t, map[string]interface{}{
			"subscription_url": "https://publisher.example.com/lib.json",
			"ssl_thumbprint":   testContentLibrarySubscriptionThumbprint,
		})
		actual := contentlibrary.ExpandSubscription(d)
		if actual == nil {
			t.Fatal("expected subscription, got nil")
		}
		if actual.SslThumbprint != testContentLibrarySubscriptionThumbprint {
			t.Fatalf("expected ssl thumbprint %q, got %q", testContentLibrarySubscriptionThumbprint, actual.SslThumbprint)
		}
		if actual.SubscriptionURL != "https://publisher.example.com/lib.json" {
			t.Fatalf("expected subscription url %q, got %q", "https://publisher.example.com/lib.json", actual.SubscriptionURL)
		}
	})
}

func TestContentLibraryFlattenSubscriptionThumbprint(t *testing.T) {
	cases := []struct {
		name       string
		configured string
		returned   string
		expected   string
	}{
		{
			name:     "not configured",
			returned: testContentLibrarySubscriptionThumbprint,
			expected: testContentLibrarySubscriptionThumbprint,
		},
		{
			name:       "returned value is used",
			configured: testContentLibrarySubscriptionThumbprint,
			returned:   "11:22:33:44:55:66:77:88:99:00:AA:BB:CC:DD:EE:FF:11:22:33:44",
			expected:   "11:22:33:44:55:66:77:88:99:00:AA:BB:CC:DD:EE:FF:11:22:33:44",
		},
		{
			name:       "not returned",
			configured: testContentLibrarySubscriptionThumbprint,
			expected:   "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := testContentLibrarySubscriptionData(t, map[string]interface{}{
				"subscription_url": "https://publisher.example.com/lib.json",
				"ssl_thumbprint":   tc.configured,
			})
			err := contentlibrary.FlattenSubscription(d, &library.Subscription{
				AuthenticationMethod: "NONE",
				SubscriptionURL:      "https://publisher.example.com/lib.json",
				SslThumbprint:        tc.returned,
			})
			if err != nil {
				t.Fatalf("error flattening subscription: %s", err)
			}
			if actual := d.Get("subscription.0.ssl_thumbprint").(string); actual != tc.expected {
				t.Fatalf("expected ssl thumbprint %q, got %q", tc.expected, actual)
			}
		})
	}
}

func TestContentLibraryFormatThumbprint(t *testing.T) {
	cases := []struct {
		value    string
		expected string
	}{
		{testContentLibrarySubscriptionThumbprint, testContentLibrarySubscriptionThumbprint},
		{"aabbccddeeff00112233445566778899aabbccdd", testContentLibrarySubscriptionThumbprint},
		{"aa:bb:cc:dd:ee:ff:00:11:22:33:44:55:66:77:88:99:aa:bb:cc:dd", testContentLibrarySubscriptionThumbprint},
		{"", ""},
	}
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			if actual := contentlibrary.FormatThumbprint(tc.value); actual != tc.expected {
				t.Fatalf("expected %q, got %q", tc.expected, actual)
			}
		})
	}
}

func TestContentLibrarySuppressThumbprintDiff(t *testing.T) {
	cases := []struct {
		name     string
		old      string
		new      string
		suppress bool
	}{
		{"identical", testContentLibrarySubscriptionThumbprint, testContentLibrarySubscriptionThumbprint, true},
		{"lower case", testContentLibrarySubscriptionThumbprint, "aa:bb:cc:dd:ee:ff:00:11:22:33:44:55:66:77:88:99:aa:bb:cc:dd", true},
		{"no colons", testContentLibrarySubscriptionThumbprint, "AABBCCDDEEFF00112233445566778899AABBCCDD", true},
		{"different thumbprint", testContentLibrarySubscriptionThumbprint, "11:22:33:44:55:66:77:88:99:00:AA:BB:CC:DD:EE:FF:11:22:33:44", false},
		{"removed", testContentLibrarySubscriptionThumbprint, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if actual := contentlibrary.SuppressThumbprintDiff("", tc.old, tc.new, nil); actual != tc.suppress {
				t.Fatalf("expected suppress %t, got %t", tc.suppress, actual)
			}
		})
	}
}

func TestContentLibraryValidateThumbprint(t *testing.T) {
	validate := resourceVSphereContentLibrary().Schema["subscription"].Elem.(*schema.Resource).Schema["ssl_thumbprint"].ValidateFunc
	cases := []struct {
		value string
		valid bool
	}{
		{testContentLibrarySubscriptionThumbprint, true},
		{"aabbccddeeff00112233445566778899aabbccdd", true},
		{"", true},
		{"AA:BB:CC", false},
		{"ZZ:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD", false},
		{"AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99", false},
	}
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			_, errs := validate(tc.value, "ssl_thumbprint")
			if valid := len(errs) == 0; valid != tc.valid {
				t.Fatalf("expected valid %t, got %t (%v)", tc.valid, valid, errs)
			}
		})
	}
}
