//go:build android

package main

/*
#include <jni.h>
#include <stdint.h>
#include <stdlib.h>

enum { OPENED, NEED_PERMISSION, FAILED };

static jobject call(JNIEnv *env, jobject o, const char *name, const char *sig, ...) {
	va_list args;
	va_start(args, sig);
	jmethodID m = (*env)->GetMethodID(env, (*env)->GetObjectClass(env, o), name, sig);
	jobject r = (*env)->CallObjectMethodV(env, o, m, args);
	va_end(args);
	return r;
}

static jstring concat(JNIEnv *env, jstring a, jstring b) {
	return call(env, a, "concat", "(Ljava/lang/String;)Ljava/lang/String;", b);
}

// view_intent is new Intent(action).setDataAndType(Uri.parse(uri), type).addFlags(flags).
static jobject view_intent(JNIEnv *env, const char *action, jstring uri, const char *type, jint flags) {
	jclass uris = (*env)->FindClass(env, "android/net/Uri");
	jmethodID parse = (*env)->GetStaticMethodID(env, uris, "parse", "(Ljava/lang/String;)Landroid/net/Uri;");
	jobject data = (*env)->CallStaticObjectMethod(env, uris, parse, uri);
	jclass intents = (*env)->FindClass(env, "android/content/Intent");
	jmethodID init = (*env)->GetMethodID(env, intents, "<init>", "(Ljava/lang/String;)V");
	jobject intent = (*env)->NewObject(env, intents, init, (*env)->NewStringUTF(env, action));
	call(env, intent, "setDataAndType", "(Landroid/net/Uri;Ljava/lang/String;)Landroid/content/Intent;",
		data, type ? (*env)->NewStringUTF(env, type) : NULL);
	call(env, intent, "addFlags", "(I)Landroid/content/Intent;", flags);
	return intent;
}

static int open_installer(JNIEnv *env, jobject ctx, const char *cache_path) {
	const jint new_task = 0x10000000, grant_read = 1;
	jstring pkg = call(env, ctx, "getPackageName", "()Ljava/lang/String;");
	jobject pm = call(env, ctx, "getPackageManager", "()Landroid/content/pm/PackageManager;");
	jboolean allowed = (*env)->CallBooleanMethod(env, pm,
		(*env)->GetMethodID(env, (*env)->GetObjectClass(env, pm), "canRequestPackageInstalls", "()Z"));
	if ((*env)->ExceptionCheck(env)) return FAILED;

	jobject intent;
	if (allowed) {
		// What FileProvider.getUriForFile returns for a file in MyGo's
		// <cache-path name="cache">. R8 renames that method in a release, so
		// it cannot be called by name.
		jstring uri = concat(env, (*env)->NewStringUTF(env, "content://"), pkg);
		uri = concat(env, uri, (*env)->NewStringUTF(env, ".mygo.files/cache/"));
		uri = concat(env, uri, (*env)->NewStringUTF(env, cache_path));
		intent = view_intent(env, "android.intent.action.VIEW", uri, "application/vnd.android.package-archive", new_task | grant_read);
	} else {
		jstring uri = concat(env, (*env)->NewStringUTF(env, "package:"), pkg);
		intent = view_intent(env, "android.settings.MANAGE_UNKNOWN_APP_SOURCES", uri, NULL, new_task);
	}
	(*env)->CallVoidMethod(env, ctx,
		(*env)->GetMethodID(env, (*env)->GetObjectClass(env, ctx), "startActivity", "(Landroid/content/Intent;)V"), intent);
	if ((*env)->ExceptionCheck(env)) return FAILED;
	return allowed ? OPENED : NEED_PERMISSION;
}

// install_apk runs open_installer on this thread, joined to the JVM for it.
static int install_apk(uintptr_t vm_ptr, uintptr_t ctx, const char *cache_path) {
	JavaVM *vm = (JavaVM *)vm_ptr;
	JNIEnv *env;
	int joined = (*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6) != JNI_OK;
	if (joined && (*vm)->AttachCurrentThread(vm, &env, NULL) != JNI_OK) return FAILED;
	(*env)->PushLocalFrame(env, 32);
	int result = open_installer(env, (jobject)ctx, cache_path);
	if (result == FAILED) {
		(*env)->ExceptionDescribe(env); // to logcat
		(*env)->ExceptionClear(env);
	}
	(*env)->PopLocalFrame(env, NULL);
	if (joined) (*vm)->DetachCurrentThread(vm);
	return result;
}
*/
import "C"

import (
	"net/http"
	"os"
	"path/filepath"
	"unsafe"

	"github.com/egoist/mygo"
)

const updateDir = "update" // in the app's cache folder

func platformUpdates() updates {
	cache, err := os.UserCacheDir()
	u := androidUpdater{
		releases: releasesPage,
		version:  mygo.App.Version(),
		dir:      filepath.Join(cache, updateDir),
		client:   http.DefaultClient,
		install:  installAndroidAPK,
	}
	return updates{enabled: err == nil && u.version != "", mobileInstall: true, check: u.check}
}

// installAndroidAPK opens the system's installer on an APK in updateDir, or
// the setting that lets OpenBar install apps while it is off.
func installAndroidAPK(apk string) error {
	p := C.CString(updateDir + "/" + filepath.Base(apk))
	defer C.free(unsafe.Pointer(p))
	switch C.install_apk(C.uintptr_t(mygo.JavaVM()), C.uintptr_t(mygo.AndroidContext()), p) {
	case C.OPENED:
		return nil
	case C.NEED_PERMISSION:
		return errNeedInstallPermission
	}
	return errOpenInstaller
}
