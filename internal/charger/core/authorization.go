package core

import "strings"

// How each protocol's charger begins the answer to a tag that the CSMS turned
// down. OCPP 1.6 chargers give it as an outcome and 2.0.1 chargers as an error.
const (
	TagRejected = "tag rejected by the CSMS"
	TagRefusal  = "the CSMS refused the tag"
)

// CSMSRefusedTag reports whether the answer to a tag says that the CSMS turned
// it down, rather than that the CSMS could not be asked.
func CSMSRefusedTag(answer string) bool {
	return strings.HasPrefix(answer, TagRejected) || strings.HasPrefix(answer, TagRefusal)
}
