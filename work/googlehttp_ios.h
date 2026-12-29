#include <CoreFoundation/CoreFoundation.h>
#include <stdint.h>

enum {
    GoogleHTTPDNSStart = 1u << 0,
    GoogleHTTPDNSDone = 1u << 1,
    GoogleHTTPConnectStart = 1u << 2,
    GoogleHTTPConnectDone = 1u << 3,
    GoogleHTTPTLSStart = 1u << 4,
    GoogleHTTPTLSDone = 1u << 5,
    GoogleHTTPTLSFailed = 1u << 6,
    GoogleHTTPReused = 1u << 7,
    GoogleHTTPWriteDone = 1u << 8,
    GoogleHTTPResponseStart = 1u << 9,
};

CFTypeRef openbarGoogleHTTPStart(uint64_t handle, const char *url, const char *method,
                                 const void *headers, size_t headersLength, const void *body, size_t bodyLength,
                                 double timeout, int singleUseBody);
void openbarGoogleHTTPCancel(CFTypeRef retainedTask);
