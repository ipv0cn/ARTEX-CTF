package server

import "strings"

// maskedPrefix is the marker of a masked secret value. It was the notify
// package's MaskedPrefix; the IM module was removed, and this constant must
// stay byte-identical because the frontend and stored configs already use it
// to recognise "this field is masked, keep the stored secret".
const maskedPrefix = "__masked__"

// isMaskedValue reports whether an echoed value is a mask marker rather than a
// real secret. Sending one back must never overwrite the stored value.
func isMaskedValue(v string) bool { return strings.HasPrefix(v, maskedPrefix) }
