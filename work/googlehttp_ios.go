//go:build ios

package main

/*
#cgo LDFLAGS: -framework Foundation -framework CoreFoundation
#include "googlehttp_ios.h"
#include <stdlib.h>
*/
import "C"

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"runtime/cgo"
	"time"
	"unsafe"

	"candle/lang"
)

type googleFoundationTransport struct{}

type googleFoundationResult struct {
	status int
	stages uint32
	body   []byte
	err    error
}

func (googleFoundationTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	trace, _ := ctx.Value(googleTokenTraceKey{}).(*googleTokenHTTPTrace)
	var singleUseBody C.int
	if trace != nil {
		trace.foundation.Store(true)
		singleUseBody = 1
	}

	var body []byte
	if req.Body != nil {
		defer req.Body.Close()
		var err error
		body, err = io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	headers := req.Header
	if headers == nil {
		headers = http.Header{}
	}
	rawHeaders, err := json.Marshal(headers)
	if err != nil {
		return nil, err
	}

	timeout := time.Minute
	if deadline, ok := ctx.Deadline(); ok {
		timeout = time.Until(deadline)
		if timeout <= 0 {
			return nil, context.DeadlineExceeded
		}
	}
	method, rawURL := C.CString(req.Method), C.CString(req.URL.String())
	defer C.free(unsafe.Pointer(method))
	defer C.free(unsafe.Pointer(rawURL))
	result := make(chan googleFoundationResult, 1)
	handle := cgo.NewHandle(result)
	task := C.openbarGoogleHTTPStart(C.uint64_t(handle), rawURL, method,
		unsafe.Pointer(unsafe.SliceData(rawHeaders)), C.size_t(len(rawHeaders)),
		unsafe.Pointer(unsafe.SliceData(body)), C.size_t(len(body)), C.double(timeout.Seconds()), singleUseBody)
	if task == 0 {
		handle.Delete()
		return nil, errors.New(lang.T("无法连接谷歌，请检查网络后重试"))
	}
	defer C.CFRelease(task)

	select {
	case <-ctx.Done():
		C.openbarGoogleHTTPCancel(task)
		return nil, ctx.Err()
	case out := <-result:
		if trace != nil {
			trace.stages.Or(googleFoundationStages(out.stages))
		}
		if out.err != nil {
			return nil, out.err
		}
		return &http.Response{
			StatusCode:    out.status,
			Status:        http.StatusText(out.status),
			Body:          io.NopCloser(bytes.NewReader(out.body)),
			ContentLength: int64(len(out.body)),
			Request:       req,
		}, nil
	}
}

//export openbarGoogleHTTPDone
func openbarGoogleHTTPDone(id C.uint64_t, status, failure C.int, stages C.uint32_t, body unsafe.Pointer, size C.size_t) {
	handle := cgo.Handle(id)
	defer handle.Delete()
	result := googleFoundationResult{status: int(status), stages: uint32(stages)}
	switch {
	case failure == 2:
		result.err = errors.New("Google: the file is too large")
	case failure == 3:
		result.err = io.ErrUnexpectedEOF
	case failure == 4:
		result.err = errors.New(lang.T("连接谷歌时无法建立安全连接，请检查网络后重试"))
	case failure != 0 || status == 0:
		result.err = errors.New(lang.T("无法连接谷歌，请检查网络后重试"))
	case status >= 300 && status < 400:
		result.err = errors.New(lang.T("谷歌请求重定向已阻止，请重试"))
	default:
		result.body = C.GoBytes(body, C.int(size))
	}
	handle.Value().(chan googleFoundationResult) <- result
}

func googleFoundationStages(flags uint32) uint32 {
	var stages uint32
	for _, step := range [...]struct{ native, goTrace uint32 }{
		{C.GoogleHTTPDNSStart, googleDNSStarted},
		{C.GoogleHTTPDNSDone, googleDNSOK},
		{C.GoogleHTTPConnectStart, googleConnectStarted},
		{C.GoogleHTTPConnectDone, googleConnectOK},
		{C.GoogleHTTPTLSStart, googleTLSStarted},
		{C.GoogleHTTPTLSDone, googleTLSOK | googleConnObtained},
		{C.GoogleHTTPTLSFailed, googleTLSFailed},
		{C.GoogleHTTPReused, googleConnObtained | googleConnReused},
		{C.GoogleHTTPWriteDone, googleConnObtained | googleRequestWritten},
		{C.GoogleHTTPResponseStart, googleResponseStarted},
	} {
		if flags&step.native != 0 {
			stages |= step.goTrace
		}
	}
	return stages
}
