//go:build e2e

package e2e_test

import (
	"bytes"
	"encoding/json"
	"net/http"
)

// attachmentMediaType is the content type of the upload body and of the download answer.
const attachmentMediaType = "application/octet-stream"

// attachmentUpdateFields returns the body fields of `attachments update`, the properties of AttachmentUpdate in the
// spec, and the object that it belongs to, which the overlay adds.
func attachmentUpdateFields() []string {
	return []string{"attachable_id", "attachable_type", "filename", "notes", "title"}
}

// AttachmentsSuite covers the attachments group. Attachments belong to the owner, whom all suites share, so every
// test attaches to an asset account it created itself and works only on its own attachments. Uploaded and downloaded
// content is checked byte for byte, with payloads that are not valid UTF-8.
type AttachmentsSuite struct {
	groupSuite
}

// binaryPayload returns content that is not valid UTF-8: a text prefix, NUL, invalid UTF-8 sequences, CR LF and every
// byte value, 64 KiB in all and without a final newline, so that any text handling of the CLI or the container
// streams changes it. The content is fixed, not random: the server sniffs the type of an upload and answers 422 for
// types it does not allow (content that starts with the bytes 0, 1, 2, ... is image/x-tga).
func (s *groupSuite) binaryPayload() []byte {
	s.T().Helper()

	const size = 64 << 10
	payload := make([]byte, 0, size+32)
	payload = append(payload, "e2e binary payload\x00\xff\xfe\x80\r\n"...)
	for i := range size {
		// 7 is coprime to 256, so every byte value occurs; the last byte is 252, not a newline.
		payload = append(payload, byte((i*7+3)%256))
	}

	return payload
}

// newAttachment returns the JSON body of an attachment record for the account accountID, with a unique file name,
// and the file name.
func newAttachment(accountID string) (string, string) {
	filename := "e2e-" + randomSuffix() + ".bin"

	return `{"filename":"` + filename + `","attachable_type":"Account","attachable_id":"` + accountID + `"}`, filename
}

// attachment returns the attributes of the attachment id on f, read through the API, or nil if it does not exist.
func (s *AttachmentsSuite) attachment(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/attachments/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// size returns the size attribute of the attachment id on f, read through the API; it is 0 before an upload.
func (s *AttachmentsSuite) size(f *firefly, id string) json.Number {
	s.T().Helper()

	size, ok := s.field(s.attachment(f, id), "size").(json.Number)
	s.Require().True(ok, "size of attachment %s is not a number", id)

	return size
}

// upload stores content as the file of the attachment id on f through the API, not the CLI.
func (s *AttachmentsSuite) upload(f *firefly, id string, content []byte) {
	s.T().Helper()

	status, res := s.raw(f, http.MethodPost, "/v1/attachments/"+id+"/upload", content)
	s.Require().Equal(http.StatusNoContent, status, "upload attachment %s: %s", id, res)
}

// requireRoundTrip uploads content to the attachment id through the CLI and requires that a CLI download prints it
// unchanged.
func (s *groupSuite) requireRoundTrip(f *firefly, id string, content []byte) {
	s.T().Helper()

	res := s.runWith(f, cliInput{stdin: string(content)}, "attachments", "upload", id)
	s.Require().Zero(res.exitCode, res.stderr)
	s.Require().Empty(res.stdout)

	res = s.run(f, "attachments", "download", id)
	s.Require().Zero(res.exitCode, res.stderr)
	s.Require().True(bytes.Equal(content, []byte(res.stdout)), "the download of attachment %s must be byte-exact", id)
}

func (s *AttachmentsSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin and creates the record without content", func() {
		account := s.storeAccount(shared)
		body, filename := newAttachment(account)

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "attachments", "store"))

		s.Equal("attachments", s.str(stored, "data", "type"))
		s.Equal(filename, s.str(stored, "data", "attributes", "filename"))
		s.Equal("Account", s.str(stored, "data", "attributes", "attachable_type"))
		s.Equal(account, s.str(stored, "data", "attributes", "attachable_id"))
		s.Equal(json.Number("0"), s.size(shared, s.str(stored, "data", "id")))
	})

	s.Run("an attachable id that does not exist is rejected with the field message", func() {
		body, _ := newAttachment(unknownID)

		res := s.runWith(shared, cliInput{stdin: body}, "attachments", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The given ID seems invalid for this model\.\n`+
			`  attachable_id: The given ID seems invalid for this model\.$`)
	})
}

func (s *AttachmentsSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the attachment by id", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))

		got := s.requireJSON(s.run(shared, "attachments", "get", id))

		s.Equal("attachments", s.str(got, "data", "type"))
		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(s.str(s.attachment(shared, id), "filename"), s.str(got, "data", "attributes", "filename"))
	})
}

func (s *AttachmentsSuite) TestList() {
	shared := s.env.shared

	s.Run("list contains the own attachment", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))

		s.Contains(s.ids(s.allPages(shared, "attachments", "list")), id)
	})

	s.Run("list --limit 1 --page 2 prints the second object", func() {
		for range 2 {
			s.storeAttachment(shared, "Account", s.storeAccount(shared))
		}

		s.requireSecondPage(shared, "attachments")
	})
}

func (s *AttachmentsSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update takes the JSON body from stdin and the change is visible", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))
		title := "e2e title " + randomSuffix()

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"title":"` + title + `","notes":"e2e"}`},
			"attachments", "update", id))

		s.Equal(title, s.str(updated, "data", "attributes", "title"))
		s.Equal(title, s.str(s.attachment(shared, id), "title"))
		s.Equal("e2e", s.str(s.attachment(shared, id), "notes"))
	})

	s.Run("update of the unstripped attributes of a get response exits 2 and sends nothing", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))
		got := s.requireJSON(s.run(shared, "attachments", "get", id))
		attributes, ok := s.field(got, "data", "attributes").(map[string]any)
		s.Require().True(ok)
		filename := s.str(attributes, "filename")
		attributes["filename"] = "e2e-renamed-" + randomSuffix() + ".bin"

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(attributes)}, "attachments", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: "+
			s.unknownFields(attributes, attachmentUpdateFields()))
		s.Equal(filename, s.str(s.attachment(shared, id), "filename"), "the attachment must be unchanged")
	})
}

// TestMove covers the fields that move an attachment to another object. The spec lacks them for an update.
func (s *AttachmentsSuite) TestMove() {
	shared := s.env.shared

	s.Run("update moves the attachment to another account and to a budget", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))

		for _, target := range []struct{ kind, id string }{
			{"Account", s.storeAccount(shared)}, {"Budget", s.storeBudget(shared)},
		} {
			body := s.jsonBody(map[string]string{"attachable_type": target.kind, "attachable_id": target.id})

			updated := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "attachments", "update", id))

			for _, attributes := range []any{s.field(updated, "data", "attributes"), s.attachment(shared, id)} {
				s.Equal(target.kind, s.str(attributes, "attachable_type"))
				s.Equal(target.id, s.str(attributes, "attachable_id"))
			}
		}
	})

	s.Run("an attachable id without its type is rejected with the field message", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))

		res := s.runWith(shared, cliInput{stdin: `{"attachable_id":"` + s.storeAccount(shared) + `"}`}, "attachments",
			"update", id)

		s.requireFailure(res, 1, `(?m)^  attachable_id: The given ID seems invalid for this model\.$`)
	})

	// This backs attachmentWithoutID in ff3, which refuses such a body, so it goes through the API.
	s.Run("the API ignores an attachable type without its id on 6.7.25", func() {
		account := s.storeAccount(shared)
		id := s.storeAttachment(shared, "Account", account)

		status, res := s.api(shared, http.MethodPut, "/v1/attachments/"+id, `{"attachable_type":"Budget"}`)

		s.Require().Equal(http.StatusOK, status, "%v", res)
		s.Equal("Account", s.str(s.attachment(shared, id), "attachable_type"))
		s.Equal(account, s.str(s.attachment(shared, id), "attachable_id"))
	})
}

func (s *AttachmentsSuite) TestUpload() {
	shared := s.env.shared

	// 6.7.25 answers with an empty list and writes the reason only to its log.
	s.Run("upload of an empty file is rejected with a hint at the reasons", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))

		res := s.run(shared, "attachments", "upload", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected; the server gives no reason, `+
			`for example an empty file or a file type it does not accept$`)
	})
}

func (s *AttachmentsSuite) TestDownload() {
	shared := s.env.shared

	s.Run("download prints the raw bytes of the file unchanged", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))
		payload := s.binaryPayload()
		s.upload(shared, id, payload)

		res := s.run(shared, "attachments", "download", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Require().Len(res.stdout, len(payload), "length of the download")
		s.True(bytes.Equal(payload, []byte(res.stdout)), "the download must be byte-exact")
	})
}

// TestAttachableTypes covers the attachable types that the spec's AttachableType lacks and the overlay adds
// (docs/firefly-iii-api.md, "Body fields"): Category is stored, uploaded and downloaded through the CLI; Transaction
// and Recurrence pass the local check, and the server rejects them. A split is attached through TransactionJournal and
// its transaction_journal_id, because Transaction takes an internal row id that the API never shows; tests do not read
// the database, so Transaction is covered only with an id that the test does not own.
func (s *AttachmentsSuite) TestAttachableTypes() {
	shared := s.env.shared

	s.Run("an attachment of the own category is stored, uploaded and downloaded", func() {
		category := s.str(s.apiStore(shared, "/v1/categories", `{"name":"e2e category `+randomSuffix()+`"}`), "id")
		body := s.jsonBody(map[string]string{
			"filename": "e2e-" + randomSuffix() + ".bin", "attachable_type": "Category", "attachable_id": category,
		})

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "attachments", "store"))

		s.Equal("Category", s.str(stored, "data", "attributes", "attachable_type"))
		s.Equal(category, s.str(stored, "data", "attributes", "attachable_id"))
		s.requireRoundTrip(shared, s.str(stored, "data", "id"), s.binaryPayload())
	})

	s.Run("an attachment of a transaction row that the test does not own is rejected with the field message", func() {
		body := s.jsonBody(map[string]string{
			"filename":        "e2e-" + randomSuffix() + ".bin",
			"attachable_type": "Transaction",
			"attachable_id":   unknownID,
		})

		res := s.runWith(shared, cliInput{stdin: body}, "attachments", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The given ID seems invalid for this model\.\n`+
			`  attachable_id: The given ID seems invalid for this model\.$`)
	})

	s.Run("an attachment of the own recurrence is rejected with the field message", func() {
		recurrenceID, _ := s.storeRecurrence(shared)
		body := s.jsonBody(map[string]string{
			"filename":        "e2e-" + randomSuffix() + ".bin",
			"attachable_type": "Recurrence",
			"attachable_id":   recurrenceID,
		})

		res := s.runWith(shared, cliInput{stdin: body}, "attachments", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The given ID seems invalid for this model\.\n`+
			`  attachable_id: The given ID seems invalid for this model\.$`)
	})
}

func (s *AttachmentsSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own attachment and prints nothing", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))

		res := s.run(shared, "attachments", "delete", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.attachment(shared, id), "the attachment must be deleted")
	})
}
