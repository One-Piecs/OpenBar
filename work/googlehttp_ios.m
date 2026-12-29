#import <Foundation/Foundation.h>
#include "googlehttp_ios.h"

extern void openbarGoogleHTTPDone(uint64_t handle, int status, int failure, uint32_t stages, void *body, size_t size);


@interface OpenBarGoogleHTTPDelegate : NSObject <NSURLSessionDataDelegate> {
@public
    uint64_t handle;
    NSData *authorizationBody;
@private
    uint32_t stages;
    BOOL oversized;
    NSMutableData *body;
}
@end

@implementation OpenBarGoogleHTTPDelegate
- (instancetype)init {
    self = [super init];
    if (self) body = [[NSMutableData alloc] init];
    return self;
}

#if !__has_feature(objc_arc)
- (void)dealloc {
    [body release];
    [authorizationBody release];
    [super dealloc];
}
#endif

- (void)URLSession:(NSURLSession *)session task:(NSURLSessionTask *)task
        willPerformHTTPRedirection:(NSHTTPURLResponse *)response newRequest:(NSURLRequest *)request
        completionHandler:(void (^)(NSURLRequest *))completionHandler {
    completionHandler(nil);
}

- (void)URLSession:(NSURLSession *)session task:(NSURLSessionTask *)task
        needNewBodyStream:(void (^)(NSInputStream *))completionHandler {
    NSInputStream *stream = authorizationBody ? [NSInputStream inputStreamWithData:authorizationBody] : nil;
#if !__has_feature(objc_arc)
    [authorizationBody release];
#endif
    authorizationBody = nil;
    completionHandler(stream);
}

- (void)URLSession:(NSURLSession *)session dataTask:(NSURLSessionDataTask *)task didReceiveData:(NSData *)data {
    const NSUInteger cap = 32u << 20;
    if (oversized) return;
    if (data.length > cap - body.length) {
        oversized = YES;
        [task cancel];
        return;
    }
    [body appendData:data];
}

- (void)URLSession:(NSURLSession *)session task:(NSURLSessionTask *)task
        didFinishCollectingMetrics:(NSURLSessionTaskMetrics *)metrics {
    for (NSURLSessionTaskTransactionMetrics *m in metrics.transactionMetrics) {
        if (m.domainLookupStartDate) stages |= GoogleHTTPDNSStart;
        if (m.domainLookupEndDate) stages |= GoogleHTTPDNSDone;
        if (m.connectStartDate) stages |= GoogleHTTPConnectStart;
        if (m.connectEndDate) stages |= GoogleHTTPConnectDone;
        if (m.secureConnectionStartDate) stages |= GoogleHTTPTLSStart;
        if (m.secureConnectionEndDate) stages |= GoogleHTTPTLSDone;
        if (m.reusedConnection) stages |= GoogleHTTPReused;
        if (m.requestEndDate) stages |= GoogleHTTPWriteDone;
        if (m.responseStartDate) stages |= GoogleHTTPResponseStart;
    }
}

- (void)URLSession:(NSURLSession *)session task:(NSURLSessionTask *)task didCompleteWithError:(NSError *)error {
    int failure = error ? 1 : 0;
    if (oversized) {
        failure = 2;
    } else if ([error.domain isEqualToString:NSURLErrorDomain]) {
        switch (error.code) {
        case NSURLErrorNetworkConnectionLost:
            failure = 3;
            break;
        case NSURLErrorSecureConnectionFailed:
        case NSURLErrorServerCertificateHasBadDate:
        case NSURLErrorServerCertificateUntrusted:
        case NSURLErrorServerCertificateHasUnknownRoot:
        case NSURLErrorServerCertificateNotYetValid:
        case NSURLErrorClientCertificateRejected:
        case NSURLErrorClientCertificateRequired:
            failure = 4;
            stages |= GoogleHTTPTLSFailed;
            break;
        }
    }
    NSHTTPURLResponse *response = (NSHTTPURLResponse *)task.response;
    int status = [response isKindOfClass:[NSHTTPURLResponse class]] ? (int)response.statusCode : 0;
    if (status != 0) stages |= GoogleHTTPResponseStart;
    openbarGoogleHTTPDone(handle, status, failure, stages, (void *)body.bytes, body.length);
}
@end

static NSURLSession *openbarGoogleSession(void) {
    static NSURLSession *session;
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        NSURLSessionConfiguration *config = [NSURLSessionConfiguration ephemeralSessionConfiguration];
        config.HTTPCookieStorage = nil;
        config.HTTPShouldSetCookies = NO;
        config.URLCache = nil;
        config.requestCachePolicy = NSURLRequestReloadIgnoringLocalCacheData;
        session = [NSURLSession sessionWithConfiguration:config delegate:nil delegateQueue:nil];
#if !__has_feature(objc_arc)
        [session retain];
#endif
    });
    return session;
}

CFTypeRef openbarGoogleHTTPStart(uint64_t handle, const char *url, const char *method,
                                 const void *headers, size_t headersLength, const void *body, size_t bodyLength,
                                 double timeout, int singleUseBody) {
    @autoreleasepool {
        NSURL *nativeURL = [NSURL URLWithString:[NSString stringWithUTF8String:url]];
        if (!nativeURL) return NULL;
        NSMutableURLRequest *request = [NSMutableURLRequest requestWithURL:nativeURL];
        request.HTTPMethod = [NSString stringWithUTF8String:method];
        request.timeoutInterval = timeout;
        NSData *headerData = [NSData dataWithBytes:headers length:headersLength];
        NSDictionary *fields = [NSJSONSerialization JSONObjectWithData:headerData options:0 error:NULL];
        for (NSString *key in fields) {
            for (NSString *value in fields[key]) [request addValue:value forHTTPHeaderField:key];
        }
        OpenBarGoogleHTTPDelegate *delegate = [[OpenBarGoogleHTTPDelegate alloc] init];
        delegate->handle = handle;
        NSURLSessionDataTask *task;
        if (singleUseBody) {
            // Supplying the stream only once prevents a second authorization-code upload.
            delegate->authorizationBody = [[NSData alloc] initWithBytes:body length:bodyLength];
            [request setValue:[NSString stringWithFormat:@"%zu", bodyLength] forHTTPHeaderField:@"Content-Length"];
            task = [openbarGoogleSession() uploadTaskWithStreamedRequest:request];
        } else {
            if (bodyLength != 0) request.HTTPBody = [NSData dataWithBytes:body length:bodyLength];
            task = [openbarGoogleSession() dataTaskWithRequest:request];
        }
        task.delegate = delegate;
#if !__has_feature(objc_arc)
        [delegate release];
#endif
        if (!task) return NULL;
        CFTypeRef retainedTask = CFRetain((__bridge CFTypeRef)task);
        [task resume];
        return retainedTask;
    }
}

void openbarGoogleHTTPCancel(CFTypeRef retainedTask) {
    [(__bridge NSURLSessionTask *)retainedTask cancel];
}
