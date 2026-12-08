# V3 transport and resource boundaries

HTTP snapshot/revision and WS responses reject unknown fields, duplicate
case-folded JSON keys (including escaped spellings), invalid UTF-8, trailing
JSON and nesting beyond 32 levels. Registered factor input uses the same
wire decoder. Existing persisted envelope format is unchanged. HTTP response
headers are capped at 64 KiB; response body limits remain 2 MiB (factor 1 MiB).
The body cap applies after automatic HTTP decompression. Cursor length and
hex length are checked before splitting/decoding. No redirect/proxy/DNS.
Malformed inputs return no publishable state; WS does not ACK a rejected
page. Only explicitly classified transport interruptions retry. These are
local trusted-owner endpoints, not a general untrusted internet API.
