// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package contentlibrary

import (
	"archive/tar"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/vmware/govmomi"
	"github.com/vmware/govmomi/ovf"
	"github.com/vmware/govmomi/vapi/library"
	"github.com/vmware/govmomi/vapi/rest"
	"github.com/vmware/govmomi/vapi/vcenter"
	"github.com/vmware/govmomi/vim25/soap"
	"github.com/vmware/terraform-provider-vsphere/vsphere/internal/helper/datastore"
	"github.com/vmware/terraform-provider-vsphere/vsphere/internal/helper/ovfdeploy"
	"github.com/vmware/terraform-provider-vsphere/vsphere/internal/helper/provider"
	"github.com/vmware/terraform-provider-vsphere/vsphere/internal/helper/structure"
)

// FromName accepts a Content Library name and returns a Library object.
func FromName(c *rest.Client, name string) (*library.Library, error) {
	log.Printf("[DEBUG] contentlibrary.FromName: Retrieving content library %s by name", name)
	clm := library.NewManager(c)
	ctx := context.TODO()
	lib, err := clm.GetLibraryByName(ctx, name)
	if err != nil {
		return nil, provider.Error(name, "FromName", err)
	}
	if lib == nil {
		return nil, provider.Error(name, "FromName", fmt.Errorf("unable to find content library (%s)", name))
	}
	log.Printf("[DEBUG] contentlibrary.FromName: Successfully retrieved content library %s", name)
	return lib, nil
}

// FromID accepts a Content Library ID and returns a Library object.
func FromID(c *rest.Client, id string) (*library.Library, error) {
	log.Printf("[DEBUG] contentlibrary.FromID: Retrieving content library %s by ID", id)
	clm := library.NewManager(c)
	ctx := context.TODO()
	lib, err := clm.GetLibraryByID(ctx, id)
	if err != nil {
		return nil, provider.Error(id, "FromID", err)
	}
	if lib == nil {
		return nil, fmt.Errorf("unable to find content library (%s)", id)
	}
	log.Printf("[DEBUG] contentlibrary.FromID: Successfully retrieved content library %s", id)
	return lib, nil
}

// CreateLibrary creates a Content Library.
func CreateLibrary(d *schema.ResourceData, restclient *rest.Client, backings []library.StorageBacking) (string, error) {
	name := d.Get("name").(string)
	log.Printf("[DEBUG] contentlibrary.CreateLibrary: Creating content library %s", name)
	clm := library.NewManager(restclient)
	ctx := context.TODO()
	description := d.Get("description").(string)
	lib := library.Library{
		Description: &description,
		Name:        name,
		Storage:     backings,
		Type:        "LOCAL",
	}
	if len(d.Get("publication").([]interface{})) > 0 {
		publication := d.Get("publication").([]interface{})[0].(map[string]interface{})
		lib.Publication = &library.Publication{
			Published:            structure.BoolPtr(publication["published"].(bool)),
			AuthenticationMethod: publication["authentication_method"].(string),
			UserName:             publication["username"].(string),
			Password:             publication["password"].(string),
		}
	}
	if subscription := ExpandSubscription(d); subscription != nil {
		lib.Subscription = subscription
		lib.Type = "SUBSCRIBED"
	}
	id, err := clm.CreateLibrary(ctx, lib)
	if err != nil {
		return "", provider.Error(name, "CreateLibrary", err)
	}
	log.Printf("[DEBUG] contentlibrary.CreateLibrary: Content library %s successfully created", name)
	return id, nil
}

// ExpandSubscription reads the subscription block from ResourceData and
// returns a Subscription, or nil if no subscription is configured.
func ExpandSubscription(d *schema.ResourceData) *library.Subscription {
	subscriptions := d.Get("subscription").([]interface{})
	if len(subscriptions) == 0 || subscriptions[0] == nil {
		return nil
	}
	subscription := subscriptions[0].(map[string]interface{})
	return &library.Subscription{
		AutomaticSyncEnabled: structure.BoolPtr(subscription["automatic_sync"].(bool)),
		OnDemand:             structure.BoolPtr(subscription["on_demand"].(bool)),
		AuthenticationMethod: subscription["authentication_method"].(string),
		UserName:             subscription["username"].(string),
		Password:             subscription["password"].(string),
		SubscriptionURL:      subscription["subscription_url"].(string),
		SslThumbprint:        FormatThumbprint(subscription["ssl_thumbprint"].(string)),
	}
}

// NormalizeThumbprint returns an SSL thumbprint in upper case with the colon
// separators removed, so thumbprints that differ only in format compare equal.
func NormalizeThumbprint(thumbprint string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(thumbprint), ":", ""))
}

// FormatThumbprint returns an SSL thumbprint in the colon-separated, upper
// case form (AA:BB:...) that the vCenter requires. A thumbprint that is not
// 40 hexadecimal characters once normalized is returned unchanged.
func FormatThumbprint(thumbprint string) string {
	normalized := NormalizeThumbprint(thumbprint)
	if len(normalized) != 40 {
		return thumbprint
	}
	pairs := make([]string, 0, 20)
	for i := 0; i < len(normalized); i += 2 {
		pairs = append(pairs, normalized[i:i+2])
	}
	return strings.Join(pairs, ":")
}

// SuppressThumbprintDiff suppresses a diff between two SSL thumbprints that
// differ only in letter case or colon separators.
func SuppressThumbprintDiff(_, oldValue, newValue string, _ *schema.ResourceData) bool {
	return NormalizeThumbprint(oldValue) == NormalizeThumbprint(newValue)
}

// DeleteLibrary deletes a Content Library.
func DeleteLibrary(c *rest.Client, lib *library.Library) error {
	log.Printf("[DEBUG] contentlibrary.DeleteLibrary: Deleting library %s", lib.Name)
	clm := library.NewManager(c)
	ctx := context.TODO()
	err := clm.DeleteLibrary(ctx, lib)
	if err != nil {
		return provider.Error(lib.ID, "DeleteLibrary", err)
	}
	log.Printf("[DEBUG] contentlibrary.DeleteLibrary: Deleting library %s", lib.Name)
	return nil
}

// ItemsFromCriteria searches a Content Library for items matching the given name and/or type.
// Both name and itemType are optional filters; if empty, they are not applied.
// nameRegex is an optional client-side regexp filter on item name; mutually exclusive with name.
func ItemsFromCriteria(c *rest.Client, libraryID string, name string, nameRegex string, itemType string) ([]*library.Item, error) {
	log.Printf("[DEBUG] contentlibrary.ItemsFromCriteria: Searching library %s for name=%q nameRegex=%q type=%q", libraryID, name, nameRegex, itemType)
	clm := library.NewManager(c)
	ctx := context.TODO()

	// The vSphere API only supports exact-match on Name; regexp filtering is done client-side.
	fi := library.FindItem{
		LibraryID: libraryID,
		Name:      name,
		Type:      itemType,
	}
	ids, err := clm.FindLibraryItems(ctx, fi)
	if err != nil {
		return nil, provider.Error(libraryID, "ItemsFromCriteria", err)
	}

	var re *regexp.Regexp
	if nameRegex != "" {
		re, err = regexp.Compile(nameRegex)
		if err != nil {
			return nil, fmt.Errorf("invalid name_regex %q: %s", nameRegex, err)
		}
	}

	items := make([]*library.Item, 0, len(ids))
	for _, id := range ids {
		item, err := clm.GetLibraryItem(ctx, id)
		if err != nil {
			return nil, provider.Error(id, "ItemsFromCriteria", err)
		}
		if re != nil && !re.MatchString(item.Name) {
			continue
		}
		items = append(items, item)
	}
	log.Printf("[DEBUG] contentlibrary.ItemsFromCriteria: Found %d item(s) in library %s", len(items), libraryID)
	return items, nil
}

// ItemFromName accepts a Content Library item name along with a Content Library and will return the item object.
func ItemFromName(c *rest.Client, l *library.Library, name string) (*library.Item, error) {
	log.Printf("[DEBUG] contentlibrary.ItemFromName: Retrieving library item %s.", name)
	clm := library.NewManager(c)
	ctx := context.TODO()
	fi := library.FindItem{
		LibraryID: l.ID,
		Name:      name,
	}
	items, err := clm.FindLibraryItems(ctx, fi)
	if err != nil {
		return nil, provider.Error(name, "ItemFromName", err)
	}
	if len(items) < 1 {
		return nil, fmt.Errorf("unable to find content library item (%s)", name)
	}
	item, err := clm.GetLibraryItem(ctx, items[0])
	if err != nil {
		return nil, err
	}
	log.Printf("[DEBUG] contentlibrary.ItemFromName: Library item %s retrieved successfully", name)
	return item, nil
}

// ItemFromID accepts a Content Library item ID and will return the item object.
func ItemFromID(c *rest.Client, id string) (*library.Item, error) {
	log.Printf("[DEBUG] contentlibrary.ItemFromID: Retrieving library item %s", id)
	clm := library.NewManager(c)
	ctx := context.TODO()
	item, err := clm.GetLibraryItem(ctx, id)
	if err != nil {
		return nil, provider.Error(id, "ItemFromID", err)
	}
	log.Printf("[DEBUG] contentlibrary.ItemFromID: Library item %s retrieved successfully", id)
	return item, nil
}

// IsContentLibraryItem accepts an ID and determines if that ID is associated with an item in a Content Library.
func IsContentLibraryItem(c *rest.Client, id string) bool {
	log.Printf("[DEBUG] contentlibrary.IsContentLibrary: Checking if %s is a content library source", id)
	item, _ := ItemFromID(c, id)
	return item != nil
}

// CreateLibraryItem creates an item in a Content Library.
func CreateLibraryItem(c *rest.Client, l *library.Library, name string, desc string, t string, file string, moid string) (*string, error) {
	log.Printf("[DEBUG] contentlibrary.CreateLibraryItem: Creating content library item %s.", name)
	clm := library.NewManager(c)
	ctx := context.TODO()
	item := library.Item{
		Description: &desc,
		LibraryID:   l.ID,
		Name:        name,
		Type:        t,
	}
	uploadSession := libraryUploadSession{
		ContentLibraryManager: clm,
		RestClient:            c,
		LibraryID:             l.ID,
	}
	if moid != "" {
		return uploadSession.cloneTemplate(moid, name, t)
	}

	id, err := clm.CreateLibraryItem(ctx, item)
	if err != nil {
		return nil, provider.Error(name, "CreateLibraryItem", err)
	}
	session, err := clm.CreateLibraryItemUpdateSession(ctx, library.Session{LibraryItemID: id})
	if err != nil {
		return nil, provider.Error(name, "CreateLibraryItem", err)
	}
	uploadSession.UploadSession = session
	defer func() {
		_ = clm.CompleteLibraryItemUpdateSession(ctx, session)
	}()

	isOva := false
	isLocal := true
	isIso := false

	if strings.HasPrefix(file, "http") {
		isLocal = false
	}
	// TODO - rely on the type attribute instead of the file extension
	if strings.HasSuffix(file, ".ova") {
		isOva = true
	}
	if strings.HasSuffix(file, ".iso") {
		isIso = true
	}

	var ovfDescriptor string
	if !isIso {
		ovfDescriptor, err = ovfdeploy.GetOvfDescriptor(file, isOva, isLocal, true)
		if err != nil {
			return nil, provider.Error(name, "CreateLibraryItem", err)
		}
	}

	switch {
	case isLocal && isOva:
		return &id, uploadSession.deployLocalOva(file, ovfDescriptor)
	case isLocal && !isOva && !isIso:
		return &id, uploadSession.deployLocalOvf(file, ovfDescriptor)
	case isLocal && isIso:
		return &id, uploadSession.deployLocalIso(file)
	case !isLocal && isOva:
		return &id, uploadSession.deployRemoteOva(file, ovfDescriptor)
	case !isLocal && !isOva:
		return &id, uploadSession.deployRemoteOvf(file)
	}

	log.Printf("[DEBUG] contentlibrary.CreateLibraryItem: Successfully created content library item %s.", name)
	return &id, nil
}

func (uploadSession *libraryUploadSession) deployRemoteOvf(file string) error {
	ctx := context.TODO()
	_, err := uploadSession.ContentLibraryManager.AddLibraryItemFileFromURI(ctx, uploadSession.UploadSession, filepath.Base(file), file)
	if err != nil {
		return err
	}
	return uploadSession.ContentLibraryManager.WaitOnLibraryItemUpdateSession(ctx, uploadSession.UploadSession, time.Second*10, func() { log.Printf("Waiting...") })
}

func (uploadSession *libraryUploadSession) deployRemoteOva(file string, ovfDescriptor string) error {
	e, err := readEnvelope(ovfDescriptor)
	if err != nil {
		return fmt.Errorf("failed to parse ovf: %s", err)
	}
	name := strings.TrimSuffix(filepath.Base(file), "ova")
	if err := uploadSession.uploadString(ovfDescriptor, name+"ovf"); err != nil {
		return err
	}
	for _, disk := range e.References {
		if err := uploadSession.uploadOvaDisksFromURL(file, disk.Href, int64(disk.Size)); err != nil {
			return err
		}
	}
	return nil
}

func (uploadSession *libraryUploadSession) deployLocalOvf(file string, ovfDescriptor string) error {
	e, err := readEnvelope(ovfDescriptor)
	if err != nil {
		return fmt.Errorf("failed to parse ovf: %s", err)
	}
	if err := uploadSession.uploadLocalFile(file); err != nil {
		return err
	}
	dir := filepath.Dir(file)
	for i := range e.References {
		if err := uploadSession.uploadLocalFile(dir + "/" + e.References[i].Href); err != nil {
			return err
		}
	}
	return nil
}

func (uploadSession *libraryUploadSession) deployLocalOva(file string, ovfDescriptor string) error {
	e, err := readEnvelope(ovfDescriptor)
	if err != nil {
		return fmt.Errorf("failed to parse ovf: %s", err)
	}
	name := strings.TrimSuffix(filepath.Base(file), "ova")
	if err := uploadSession.uploadString(ovfDescriptor, name+"ovf"); err != nil {
		return err
	}
	return uploadSession.uploadOvaDisksFromLocal(file, e)
}

func (uploadSession *libraryUploadSession) deployLocalIso(file string) error {
	if err := uploadSession.uploadLocalFile(file); err != nil {
		return err
	}
	return nil
}

type libraryUploadSession struct {
	ContentLibraryManager *library.Manager
	RestClient            *rest.Client
	UploadSession         string
	LibraryID             string
}

func (uploadSession libraryUploadSession) cloneTemplate(moid string, name string, templateType string) (*string, error) {
	ctx := context.TODO()
	if templateType == "ovf" {
		ovfItem := vcenter.OVF{
			Spec: vcenter.CreateSpec{
				Name: name,
			},
			Source: vcenter.ResourceID{
				Value: moid,
			},
			Target: vcenter.LibraryTarget{
				LibraryID: uploadSession.LibraryID,
			},
		}
		id, err := vcenter.NewManager(uploadSession.RestClient).CreateOVF(ctx, ovfItem)
		if err != nil {
			return nil, err
		}
		return &id, nil
	}
	return nil, fmt.Errorf("unsupported template type. Only ovf can be used when cloning from vCenter")
}

func (uploadSession libraryUploadSession) uploadString(data string, name string) error {
	stringReader := strings.NewReader(data)
	openFile := io.Reader(stringReader)
	size := int64(len([]byte(data)))
	return uploadSession.upload(name, &openFile, size)
}

func (uploadSession libraryUploadSession) uploadLocalFile(file string) error {
	openFile, size, err := openLocalFile(file)
	if err != nil {
		return err
	}

	return uploadSession.upload(filepath.Base(file), openFile, *size)
}

func openLocalFile(file string) (*io.Reader, *int64, error) {
	file = filepath.Clean(file)
	openFile, err := os.Open(file)
	if err != nil {
		return nil, nil, err
	}
	statFile, err := openFile.Stat()
	if err != nil {
		return nil, nil, err
	}
	openFileReader := io.Reader(openFile)
	size := statFile.Size()
	return &openFileReader, &size, nil
}

func (uploadSession libraryUploadSession) uploadOvaDisksFromLocal(ovaFilePath string, envelope *ovf.Envelope) error {
	ovaFile, _, err := openLocalFile(ovaFilePath)
	if err != nil {
		return err
	}

	for _, disk := range envelope.References {
		size := disk.Size
		fileName := disk.Href
		if err = uploadSession.findAndUploadDiskFromOva(*ovaFile, fileName, int64(size)); err != nil {
			return err
		}
	}
	return err
}

func (uploadSession libraryUploadSession) uploadOvaDisksFromURL(ovfFilePath string, diskName string, size int64) error {
	client := &http.Client{}
	req, err := http.NewRequest("GET", ovfFilePath, nil)
	if err != nil {
		return fmt.Errorf("error creating request for %s: %w", ovfFilePath, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("error performing GET request to %s: %w", ovfFilePath, err)
	}
	if resp != nil && resp.Body != nil {
		defer func() {
			if err := resp.Body.Close(); err != nil {
				log.Printf("[WARN] failed to close HTTP response body: %v", err)
			}
		}()
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("got status %d (%s) while getting file from %s", resp.StatusCode, http.StatusText(resp.StatusCode), ovfFilePath)
	}

	err = uploadSession.findAndUploadDiskFromOva(resp.Body, diskName, size)
	if err != nil {
		return fmt.Errorf("error processing OVA data for disk %s: %w", diskName, err)
	}

	return nil
}

func (uploadSession libraryUploadSession) findAndUploadDiskFromOva(ovaFile io.Reader, diskName string, size int64) error {
	log.Printf("[DEBUG] findAndUploadDiskFromOva: Finding %s", diskName)
	ovaReader := tar.NewReader(ovaFile)
	for {
		fileHdr, err := ovaReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if fileHdr.Name == diskName {
			log.Printf("[DEBUG] findAndUploadDiskFromOva: %s found", diskName)
			ioOvaReader := io.Reader(ovaReader)
			err = uploadSession.upload(diskName, &ioOvaReader, size)
			if err != nil {
				return fmt.Errorf("error while uploading the file %s %s", diskName, err)
			}
			return nil
		}
	}
	return fmt.Errorf("disk %s not found inside ova", diskName)
}

func readEnvelope(data string) (*ovf.Envelope, error) {
	e, err := ovf.Unmarshal(strings.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("failed to parse ovf: %s", err)
	}

	return e, nil
}

func (uploadSession libraryUploadSession) upload(name string, file *io.Reader, size int64) error {
	ctx := context.TODO()

	info := library.UpdateFile{
		Name:       name,
		SourceType: "PUSH",
		Size:       size,
	}

	update, err := uploadSession.ContentLibraryManager.AddLibraryItemFile(ctx, uploadSession.UploadSession, info)
	if err != nil {
		return err
	}

	p := soap.DefaultUpload
	p.ContentLength = size
	u, err := url.Parse(update.UploadEndpoint.URI)
	if err != nil {
		return err
	}
	return uploadSession.RestClient.Upload(ctx, *file, u, &p)
}

// DeleteLibraryItem deletes an item from a Content Library.
func DeleteLibraryItem(c *rest.Client, item *library.Item) error {
	log.Printf("[DEBUG] contentlibrary.DeleteLibraryItem: Deleting content library item %s.", item.Name)
	clm := library.NewManager(c)
	ctx := context.TODO()
	err := clm.DeleteLibraryItem(ctx, item)
	if err != nil {
		return err
	}
	log.Printf("[DEBUG] contentlibrary.DeleteLibraryItem: Successfully deleted content library item %s.", item.Name)
	return nil
}

// ExpandStorageBackings takes ResourceData, and returns a list of StorageBackings.
func ExpandStorageBackings(c *govmomi.Client, d *schema.ResourceData) ([]library.StorageBacking, error) {
	log.Printf("[DEBUG] contentlibrary.ExpandStorageBackings: Expanding OVF storage backing.")
	var sb []library.StorageBacking
	for _, dsID := range d.Get("storage_backing").(*schema.Set).List() {
		ds, err := datastore.FromID(c, dsID.(string))
		if err != nil {
			return nil, provider.Error(d.Id(), "ExpandStorageBackings", err)
		}
		sb = append(sb, library.StorageBacking{
			DatastoreID: ds.Reference().Value,
			Type:        "DATASTORE",
		})
	}
	log.Printf("[DEBUG] contentlibrary.ExpandStorageBackings: Successfully expanded OVF storage backing.")
	return sb, nil
}

// FlattenPublication takes a Publication sub resource and sets it in ResourceData.
func FlattenPublication(d *schema.ResourceData, publication *library.Publication) error {
	if publication == nil {
		return nil
	}
	log.Printf("[DEBUG] contentlibrary.FlattenPublication: Flattening publication.")
	flatPublication := map[string]interface{}{}
	flatPublication["authentication_method"] = publication.AuthenticationMethod
	flatPublication["username"] = publication.UserName
	flatPublication["password"] = d.Get("publication.0.password").(string)
	flatPublication["publish_url"] = publication.PublishURL
	flatPublication["published"] = publication.Published
	return d.Set("publication", []interface{}{flatPublication})
}

// FlattenSubscription takes a Subscription sub resource and sets it in ResourceData.
func FlattenSubscription(d *schema.ResourceData, subscription *library.Subscription) error {
	if subscription == nil {
		return nil
	}
	log.Printf("[DEBUG] contentlibrary.FlattenSubscription: Flattening subscription.")
	flatSubscription := map[string]interface{}{}
	flatSubscription["authentication_method"] = subscription.AuthenticationMethod
	flatSubscription["username"] = subscription.UserName
	flatSubscription["password"] = d.Get("subscription.0.password").(string)
	flatSubscription["subscription_url"] = subscription.SubscriptionURL
	flatSubscription["automatic_sync"] = subscription.AutomaticSyncEnabled
	flatSubscription["on_demand"] = subscription.OnDemand
	flatSubscription["ssl_thumbprint"] = subscription.SslThumbprint
	return d.Set("subscription", []interface{}{flatSubscription})
}

// FlattenStorageBackings takes a list of StorageBackings, and returns a list of datastore IDs.
func FlattenStorageBackings(d *schema.ResourceData, sb []library.StorageBacking) error {
	log.Printf("[DEBUG] contentlibrary.FlattenStorageBackings: Flattening OVF storage backing.")
	var sbl []string
	for _, backing := range sb {
		if backing.Type == "DATASTORE" {
			sbl = append(sbl, backing.DatastoreID)
		}
	}
	log.Printf("[DEBUG] contentlibrary.FlattenStorageBackings: Successfully flattened OVF storage backing.")
	return d.Set("storage_backing", sbl)
}

// MapNetworkDevices maps NICs defined in the OVF to networks..
func MapNetworkDevices(d *schema.ResourceData) []vcenter.NetworkMapping {
	var nm []vcenter.NetworkMapping
	nics := d.Get("network_interface").([]interface{})
	for _, di := range nics {
		dm := di.(map[string]interface{})["ovf_mapping"].(string)
		dd := di.(map[string]interface{})["network_id"].(string)
		nm = append(nm, vcenter.NetworkMapping{Key: dm, Value: dd})
	}
	return nm
}
