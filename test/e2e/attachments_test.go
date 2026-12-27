//go:build e2e

package e2e_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

// attachmentMediaType is the content type of the upload body and of the download answer.
const attachmentMediaType = "application/octet-stream"

// attachmentUpdateFields returns the body fields of `attachments update`, the properties of AttachmentUpdate in the
// spec.
func attachmentUpdateFields() []string {
	return []string{"filename", "notes", "title"}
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
func (s *AttachmentsSuite) binaryPayload() []byte {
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

// filenames returns the file names of all attachments on f, read through the API.
func (s *AttachmentsSuite) filenames(f *firefly) []string {
	s.T().Helper()

	attachments := s.apiAll(f, "/v1/attachments", nil)
	names := make([]string, 0, len(attachments))
	for _, attachment := range attachments {
		names = append(names, s.str(attachment, "attributes", "filename"))
	}

	return names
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

// download returns the file of the attachment id on f, read through the API, not the CLI.
func (s *AttachmentsSuite) download(f *firefly, id string) []byte {
	s.T().Helper()

	status, content := s.raw(f, http.MethodGet, "/v1/attachments/"+id+"/download", nil)
	s.Require().Equal(http.StatusOK, status, "download attachment %s", id)

	return content
}

// requireRoundTrip uploads content to the attachment id through the CLI and requires that a CLI download prints it
// unchanged.
func (s *AttachmentsSuite) requireRoundTrip(f *firefly, id string, content []byte) {
	s.T().Helper()

	res := s.runWith(f, cliInput{stdin: string(content)}, "attachments", "upload", id)
	s.Require().Zero(res.exitCode, res.stderr)
	s.Require().Empty(res.stdout)

	res = s.run(f, "attachments", "download", id)
	s.Require().Zero(res.exitCode, res.stderr)
	s.Require().True(bytes.Equal(content, []byte(res.stdout)), "the download of attachment %s must be byte-exact", id)
}

// requireUploaded requires that the attachment id on f holds exactly content.
func (s *AttachmentsSuite) requireUploaded(f *firefly, id string, content []byte) {
	s.T().Helper()

	s.Require().Equal(json.Number(strconv.Itoa(len(content))), s.size(f, id), "size of attachment %s", id)
	s.Require().True(bytes.Equal(content, s.download(f, id)), "content of attachment %s differs", id)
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

	s.Run("store rejects an unknown body field with exit code 2 and sends nothing", func() {
		body, filename := newAttachment(s.storeAccount(shared))

		res := s.runWith(shared, cliInput{stdin: strings.Replace(body, "{", `{"size":1,`, 1)}, "attachments", "store")

		s.requireFailure(res, 2, `(?m)^error: usage error: -: invalid request: unknown fields: size$`)
		s.NotContains(s.filenames(shared), filename, "the attachment must not exist")
	})

	s.Run("an attachable id that does not exist is rejected with the field message", func() {
		body, _ := newAttachment(unknownID)

		res := s.runWith(shared, cliInput{stdin: body}, "attachments", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The given ID seems invalid for this model\.\n`+
			`  attachable_id: The given ID seems invalid for this model\.$`)
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		account := s.storeAccount(shared)
		bodies, filenames := make([]string, 3), make([]string, 3)
		for i := range bodies {
			bodies[i], filenames[i] = newAttachment(account)
		}
		bodies[1] = strings.Replace(bodies[1], "{", `{"bogus":1,`, 1)
		stdin := `{"body":` + bodies[0] + "}\n" + `{"body":` + bodies[1] + "}\n" + `{"body":` + bodies[2] + "}\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "attachments", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			s.Equal(filenames[i], s.str(s.decodeJSON(lines[i].Body), "data", "attributes", "filename"))
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: bogus", lines[1].Error)
		names := s.filenames(shared)
		s.Contains(names, filenames[0])
		s.NotContains(names, filenames[1], "the attachment of the invalid line must not exist")
		s.Contains(names, filenames[2])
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

	s.Run("get of an unknown id is not found", func() {
		s.requireFailure(s.run(shared, "attachments", "get", unknownID), 1, `(?m)^error: firefly api: not found: `)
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

	s.Run("update of an unknown id is not found", func() {
		res := s.runWith(shared, cliInput{stdin: `{"title":"e2e"}`}, "attachments", "update", unknownID)

		s.requireFailure(res, 1, `(?m)^error: firefly api: not found: `)
	})
}

func (s *AttachmentsSuite) TestUpload() {
	shared := s.env.shared

	s.Run("upload sends the raw bytes of stdin unchanged and prints nothing", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))
		payload := s.binaryPayload()

		res := s.runWith(shared, cliInput{stdin: string(payload)}, "attachments", "upload", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.requireUploaded(shared, id, payload)
	})

	s.Run("upload sends the raw bytes of a file unchanged", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))
		payload := s.binaryPayload()
		in := cliInput{files: map[string]string{"payload.bin": string(payload)}}

		res := s.runWith(shared, in, "attachments", "upload", id, inputPath("payload.bin"))

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.requireUploaded(shared, id, payload)
	})

	s.Run("upload sends text unchanged, without adding or removing a newline", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))
		payload := []byte("line one\nline two without newline")

		res := s.runWith(shared, cliInput{stdin: string(payload)}, "attachments", "upload", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.requireUploaded(shared, id, payload)
	})

	s.Run("upload of two inputs is a usage error and sends nothing", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))
		in := cliInput{files: map[string]string{"a.bin": "a", "b.bin": "b"}}

		res := s.runWith(shared, in, "attachments", "upload", id, inputPath("a.bin"), inputPath("b.bin"))

		s.requireUsage(res, `error: usage error: attachments upload: unexpected argument "/in/b.bin", `+
			`see 'ff3 help attachments upload'`)
		s.Equal(json.Number("0"), s.size(shared, id), "nothing must be uploaded")
	})

	s.Run("upload of a directory fails with exit code 1 and sends nothing", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))
		in := cliInput{files: map[string]string{"payload.bin": "content"}}

		res := s.runWith(shared, in, "attachments", "upload", id, inputDir)

		s.requireFailure(res, 1, `(?m)^error: read /in: read input: read /in: is a directory$`)
		s.Equal(json.Number("0"), s.size(shared, id), "nothing must be uploaded")
	})

	s.Run("upload --batch is a usage error and sends nothing", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))
		stdin := `{"path":{"id":"` + id + `"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "attachments", "upload", "--batch")

		s.requireUsage(res,
			"error: usage error: attachments upload: --batch not supported, see 'ff3 help attachments upload'")
		s.Equal(json.Number("0"), s.size(shared, id), "nothing must be uploaded")
	})

	// 6.7.23 answers with an empty list and writes the reason only to its log.
	s.Run("upload of an empty file is rejected with a hint at the reasons", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))

		res := s.run(shared, "attachments", "upload", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected; the server gives no reason, `+
			`for example an empty file or a file type it does not accept$`)
	})

	s.Run("upload to an unknown id is not found", func() {
		res := s.runWith(shared, cliInput{stdin: "content"}, "attachments", "upload", unknownID)

		s.requireFailure(res, 1, `(?m)^error: firefly api: not found: `)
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

	s.Run("download of a text file adds no newline", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))
		s.upload(shared, id, []byte("no newline at the end"))

		res := s.run(shared, "attachments", "download", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Equal("no newline at the end", res.stdout)
	})

	s.Run("download of an unknown id is not found", func() {
		s.requireFailure(s.run(shared, "attachments", "download", unknownID), 1,
			`(?m)^error: firefly api: not found: Resource not found$`)
	})

	s.Run("download --batch is a usage error", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))
		stdin := `{"path":{"id":"` + id + `"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "attachments", "download", "--batch")

		s.requireUsage(res,
			"error: usage error: attachments download: --batch not supported, see 'ff3 help attachments download'")
	})

	s.Run("download with a second positional argument is a usage error", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))

		s.requireUsage(s.run(shared, "attachments", "download", id, "copy.bin"),
			`error: usage error: attachments download: unexpected argument "copy.bin", `+
				`see 'ff3 help attachments download'`)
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

	s.Run("an attachment of the journal of an own split is stored, uploaded and downloaded", func() {
		_, journal := s.storeTransaction(shared,
			withdrawal(s.storeAccount(shared), "e2e attached "+randomSuffix(), "2026-05-03", "1"))
		body := s.jsonBody(map[string]string{
			"filename":        "e2e-" + randomSuffix() + ".bin",
			"attachable_type": "TransactionJournal",
			"attachable_id":   journal,
		})

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "attachments", "store"))

		s.Equal("TransactionJournal", s.str(stored, "data", "attributes", "attachable_type"))
		s.Equal(journal, s.str(stored, "data", "attributes", "attachable_id"))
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

	s.Run("delete of an unknown id is not found", func() {
		s.requireFailure(s.run(shared, "attachments", "delete", unknownID), 1, `(?m)^error: firefly api: not found: `)
	})
}

func (s *AttachmentsSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help attachments lists the verbs of the group", func() {
		res := s.run(shared, "help", "attachments")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{"delete", "download", "get", "list", "store", "update", "upload"} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("help attachments upload lists the raw body and --dry-run, but not --batch", func() {
		s.requireOperationHelp(s.run(shared, "help", "attachments", "upload"), operationHelp{
			usage:   "Usage: ff3 [global flags] attachments upload [flags] <id> [input]",
			args:    []string{"<id>"},
			rawBody: true,
		})
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "attachments", "frob"),
			`error: usage error: unknown command "attachments frob", see 'ff3 help attachments'`)
	})
}
