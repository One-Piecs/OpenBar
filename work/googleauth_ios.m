#import <UIKit/UIKit.h>
#import <AuthenticationServices/AuthenticationServices.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

extern void openbarGoogleAuthDone(uint64_t sessionID, char *raw, int failed);

@interface OpenBarAuthPresenter : NSObject <ASWebAuthenticationPresentationContextProviding>
@end

@implementation OpenBarAuthPresenter
- (ASPresentationAnchor)presentationAnchorForWebAuthenticationSession:(ASWebAuthenticationSession *)session {
    UIWindow *fallback = nil;
    for (UIScene *scene in UIApplication.sharedApplication.connectedScenes) {
        if (![scene isKindOfClass:[UIWindowScene class]]) continue;
        UIWindowScene *ws = (UIWindowScene *)scene;
        for (UIWindow *w in ws.windows) {
            if (w.isKeyWindow) return w;
            if (!fallback) fallback = w;
        }
    }
    return fallback;
}
@end

static ASWebAuthenticationSession *gSession = nil;
static OpenBarAuthPresenter *gPresenter = nil;
static uint64_t gSessionID = 0;

static void openbar_web_auth_stop(void) {
    ASWebAuthenticationSession *old = gSession;
    gSessionID = 0;
    gSession = nil;
    [old cancel];
}

static void openbar_web_auth_begin(uint64_t sessionID, NSString *urlString, NSString *scheme) {
    openbar_web_auth_stop();
    NSURL *url = [NSURL URLWithString:urlString];
    if (!url) {
        openbarGoogleAuthDone(sessionID, NULL, 1);
        return;
    }
    if (!gPresenter) gPresenter = [[OpenBarAuthPresenter alloc] init];
    gSessionID = sessionID;
    gSession = [[ASWebAuthenticationSession alloc] initWithURL:url callbackURLScheme:scheme completionHandler:^(NSURL *callbackURL, NSError *error) {
        dispatch_async(dispatch_get_main_queue(), ^{
            if (sessionID != gSessionID) return;
            gSessionID = 0;
            gSession = nil;
            const char *raw = callbackURL.absoluteString.UTF8String;
            BOOL canceled = [error.domain isEqualToString:ASWebAuthenticationSessionErrorDomain] &&
                            error.code == ASWebAuthenticationSessionErrorCodeCanceledLogin;
            openbarGoogleAuthDone(sessionID, (char *)raw, !raw && !canceled);
        });
    }];
    gSession.presentationContextProvider = gPresenter;
    gSession.prefersEphemeralWebBrowserSession = NO;
    if (![gSession start]) {
        gSessionID = 0;
        gSession = nil;
        openbarGoogleAuthDone(sessionID, NULL, 1);
    }
}

void openbar_web_auth(uint64_t sessionID, const char *url, const char *scheme) {
    char *u = strdup(url);
    char *s = strdup(scheme);
    dispatch_async(dispatch_get_main_queue(), ^{
        NSString *us = [NSString stringWithUTF8String:u];
        NSString *ss = [NSString stringWithUTF8String:s];
        free(u);
        free(s);
        openbar_web_auth_begin(sessionID, us, ss);
    });
}

void openbar_web_auth_cancel(uint64_t sessionID) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (sessionID == gSessionID) openbar_web_auth_stop();
    });
}
