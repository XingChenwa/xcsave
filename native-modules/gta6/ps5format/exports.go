package ps5format

import "regexp"

// StoryLeafPattern matches GTA VI story slot files inside a PS5 savedata image.
var StoryLeafPattern = asavStoryLeafPattern

// Exported wrappers used by integration tests that simulate the console
// encrypt/decrypt service and by callers that need ASAV details.
func EncodeStory(jsav, template []byte, name string) ([]byte, error) {
	return asavEncodeStory(jsav, template, name)
}

func Encode(jsav, template []byte, autosave *bool, newSlot []byte) ([]byte, error) {
	return asavEncode(jsav, template, autosave, newSlot)
}

func Verify(data []byte) []string { return asavVerify(data) }

func Decode(data []byte) ([]byte, error) { return asavDecode(data) }

func ReplaceStoryWrapper(data, payload []byte) ([]byte, error) {
	return replaceStoryWrapper(data, payload)
}

func UnwrapSLAYER(data []byte) (string, []byte, error) { return unwrapSlayer(data) }

func ParseSFOAccount(raw []byte) (string, error) { return parsePS5UploadSFOAccount(raw) }

func ReverseAccount(account string) string { return reversePS5UploadAccount(account) }

func AccountMatches(sfoAccount, metadataAccount string) bool {
	return ps5UploadAccountMatches(sfoAccount, metadataAccount)
}

func IsStoryLeaf(name string) bool { return asavStoryLeafPattern.MatchString(name) }

func VerifyUploadRoundTrip(workspacePath, returnedZipPath, leaf string) error {
	return verifyPS5UploadRoundTrip(workspacePath, returnedZipPath, leaf)
}

// ensure regexp stays linked for callers that use StoryLeafPattern directly.
var _ *regexp.Regexp = StoryLeafPattern
