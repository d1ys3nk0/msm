//go:build darwin && cgo

// Package preferences accesses the current user's exact CoreFoundation preference domains.
package preferences

/*
#cgo LDFLAGS: -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <stdlib.h>
#include <stdint.h>
static CFTypeRef plist_read(CFDataRef d) { return CFPropertyListCreateWithData(NULL,d,kCFPropertyListImmutable,NULL,NULL); }
static CFDataRef plist_write(CFTypeRef v) { return CFPropertyListCreateData(NULL,v,kCFPropertyListBinaryFormat_v1_0,0,NULL); }
static CFStringRef str(const char *p, CFIndex n) { return CFStringCreateWithBytes(NULL, (const UInt8*)p, n, kCFStringEncodingUTF8, false); }
static CFStringRef host(int h) { return h ? kCFPreferencesCurrentHost : kCFPreferencesAnyHost; }
static CFStringRef domain(CFStringRef d, int global) { return global ? kCFPreferencesAnyApplication : d; }
static CFArrayRef domains(int h) { return CFPreferencesCopyApplicationList(kCFPreferencesCurrentUser, host(h)); }
static CFArrayRef keys(CFStringRef d, int global, int h) { return CFPreferencesCopyKeyList(domain(d,global),kCFPreferencesCurrentUser,host(h)); }
static CFTypeRef readval(CFStringRef k, CFStringRef d, int global, int h) { return CFPreferencesCopyValue(k,domain(d,global),kCFPreferencesCurrentUser,host(h)); }
static int syncdom(CFStringRef d, int global, int h) { return CFPreferencesSynchronize(domain(d,global),kCFPreferencesCurrentUser,host(h)); }
static void writeval(CFStringRef k, CFTypeRef v, CFStringRef d, int global, int h) { CFPreferencesSetValue(k,v,domain(d,global),kCFPreferencesCurrentUser,host(h)); }
static int kind(CFTypeRef v) {
 CFTypeID t=CFGetTypeID(v);
 if(t==CFBooleanGetTypeID()) return 1;
 if(t==CFNumberGetTypeID()) return CFNumberIsFloatType((CFNumberRef)v) ? 3 : 2;
 if(t==CFStringGetTypeID()) return 4;
 if(t==CFDataGetTypeID()) return 5;
 if(t==CFDateGetTypeID()) return 6;
 if(t==CFArrayGetTypeID()) return 7;
 if(t==CFDictionaryGetTypeID()) return 8;
 return 0;
}
static int64_t integer(CFTypeRef v, int *ok) { int64_t n=0; *ok=CFNumberGetValue((CFNumberRef)v,kCFNumberSInt64Type,&n); return n; }
static double real(CFTypeRef v) { double n=0; CFNumberGetValue((CFNumberRef)v,kCFNumberDoubleType,&n); return n; }
static CFTypeRef mkint(int64_t n) { return CFNumberCreate(NULL,kCFNumberSInt64Type,&n); }
static CFTypeRef mkreal(double n) { return CFNumberCreate(NULL,kCFNumberDoubleType,&n); }
static CFTypeRef mkbool(int b) { return CFRetain(b ? kCFBooleanTrue : kCFBooleanFalse); }
static CFTypeRef mkdata(const void *p, CFIndex n) { return CFDataCreate(NULL,p,n); }
static CFTypeRef mkdate(double n) { return CFDateCreate(NULL,n); }
static CFMutableArrayRef mkarray(void) { return CFArrayCreateMutable(NULL,0,&kCFTypeArrayCallBacks); }
static void append(CFMutableArrayRef a, CFTypeRef v) { CFArrayAppendValue(a,v); }
static CFMutableDictionaryRef mkdict(void) { return CFDictionaryCreateMutable(NULL,0,&kCFTypeDictionaryKeyCallBacks,&kCFTypeDictionaryValueCallBacks); }
static void put(CFMutableDictionaryRef d, CFStringRef k, CFTypeRef v) { CFDictionarySetValue(d,k,v); }
static void dictitems(CFDictionaryRef d, const void **k, const void **v) { CFDictionaryGetKeysAndValues(d,k,v); }
static CFTypeRef item(CFArrayRef a, CFIndex i) { return CFArrayGetValueAtIndex(a,i); }
static CFTypeRef retain(CFTypeRef p) { return CFRetain(p); }
static void release(CFTypeRef p) { if(p) CFRelease(p); }
*/
import "C"

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"
	"unsafe"

	"github.com/d1ys3nk0/msm/snapshot"
)

type Backend struct{}

func New() (*Backend, error) { return &Backend{}, nil }
func scope(s string) (C.int, error) {
	switch s {
	case "any-host":
		return 0, nil
	case "current-host":
		return 1, nil
	}
	return 0, fmt.Errorf("invalid preference scope %q", s)
}
func cfstr(s string) C.CFStringRef {
	p := C.CBytes([]byte(s))
	defer C.free(p)
	return C.str((*C.char)(p), C.CFIndex(len(s)))
}
func gostr(s C.CFStringRef) (string, error) {
	n := C.CFStringGetLength(s)
	max := C.CFStringGetMaximumSizeForEncoding(n, C.kCFStringEncodingUTF8)
	if max < 0 {
		return "", errors.New("invalid CF string")
	}
	buf := make([]byte, int(max)+1)
	var used C.CFIndex
	count := C.CFStringGetBytes(s, C.CFRange{location: 0, length: n}, C.kCFStringEncodingUTF8, 0, 0, (*C.UInt8)(unsafe.Pointer(&buf[0])), max, &used)
	if count != n {
		return "", errors.New("cannot encode CF string as UTF-8")
	}
	return string(buf[:int(used)]), nil
}
func dom(s string) (C.CFStringRef, C.int, error) {
	if s == "" {
		return 0, 0, errors.New("empty preference domain")
	}
	if s == "NSGlobalDomain" {
		return 0, 1, nil
	}
	d := cfstr(s)
	if d == 0 {
		return 0, 0, errors.New("invalid domain")
	}
	return d, 0, nil
}
func list(a C.CFArrayRef) ([]string, error) {
	out := []string{}
	if a == 0 {
		return out, nil
	}
	defer C.release(C.CFTypeRef(a))
	for i := C.CFIndex(0); i < C.CFArrayGetCount(a); i++ {
		v := C.item(a, i)
		if C.kind(v) != 4 {
			return nil, errors.New("non-string preference name")
		}
		s, e := gostr(C.CFStringRef(v))
		if e != nil {
			return nil, e
		}
		out = append(out, s)
	}
	sort.Strings(out)
	return out, nil
}
func (*Backend) Domains(s string) ([]string, error) {
	h, e := scope(s)
	if e != nil {
		return nil, e
	}
	native := C.domains(h)
	if native == 0 {
		return nil, errors.New("cannot enumerate preference domains")
	}
	names, e := list(native)
	if e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	out := []string{}
	for _, name := range names {
		if name == "kCFPreferencesAnyApplication" || name == ".GlobalPreferences" {
			name = "NSGlobalDomain"
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out, nil
}
func (*Backend) Keys(s, d string) ([]string, error) {
	h, e := scope(s)
	if e != nil {
		return nil, e
	}
	cd, g, e := dom(d)
	if e != nil {
		return nil, e
	}
	defer C.release(C.CFTypeRef(cd))
	if C.syncdom(cd, g, h) == 0 {
		return nil, errors.New("preference synchronization failed")
	}
	return list(C.keys(cd, g, h))
}
func (*Backend) Read(s, d, k string, synchronize bool) (snapshot.Value, bool, error) {
	h, e := scope(s)
	if e != nil {
		return snapshot.Value{}, false, e
	}
	cd, g, e := dom(d)
	if e != nil {
		return snapshot.Value{}, false, e
	}
	defer C.release(C.CFTypeRef(cd))
	ck := cfstr(k)
	if ck == 0 {
		return snapshot.Value{}, false, errors.New("invalid key")
	}
	defer C.release(C.CFTypeRef(ck))
	if synchronize && C.syncdom(cd, g, h) == 0 {
		return snapshot.Value{}, false, errors.New("preference synchronization failed")
	}
	v := C.readval(ck, cd, g, h)
	if v == 0 {
		return snapshot.Value{}, false, nil
	}
	defer C.release(v)
	x, e := encode(v)
	return x, true, e
}
func (*Backend) Write(s, d, k string, v snapshot.Value) error {
	h, e := scope(s)
	if e != nil {
		return e
	}
	cd, g, e := dom(d)
	if e != nil {
		return e
	}
	defer C.release(C.CFTypeRef(cd))
	ck := cfstr(k)
	if ck == 0 {
		return errors.New("invalid key")
	}
	defer C.release(C.CFTypeRef(ck))
	cv, e := decode(v)
	if e != nil {
		return e
	}
	defer C.release(cv)
	C.writeval(ck, cv, cd, g, h)
	if C.syncdom(cd, g, h) == 0 {
		return errors.New("preference synchronization failed")
	}
	return nil
}
func value(t string, v any) (snapshot.Value, error) {
	b, e := json.Marshal(v)
	return snapshot.Value{Type: t, Value: b}, e
}
func encode(v C.CFTypeRef) (snapshot.Value, error) {
	switch C.kind(v) {
	case 1:
		return value("bool", C.CFBooleanGetValue(C.CFBooleanRef(v)) != 0)
	case 2:
		if u, err := unsignedNumber(v); err == nil {
			return value("int", u)
		}
		var ok C.int
		n := int64(C.integer(v, &ok))
		if ok == 0 {
			u, err := unsignedNumber(v)
			if err != nil {
				return snapshot.Value{}, err
			}
			return value("int", u)
		}
		return value("int", n)
	case 3:
		f := float64(C.real(v))
		switch {
		case math.IsNaN(f):
			return value("float", "nan")
		case math.IsInf(f, 1):
			return value("float", "+inf")
		case math.IsInf(f, -1):
			return value("float", "-inf")
		}
		return value("float", f)
	case 4:
		s, e := gostr(C.CFStringRef(v))
		if e != nil {
			return snapshot.Value{}, e
		}
		return value("string", s)
	case 5:
		n := C.CFDataGetLength(C.CFDataRef(v))
		return value("data", C.GoBytes(unsafe.Pointer(C.CFDataGetBytePtr(C.CFDataRef(v))), C.int(n)))
	case 6:
		f := float64(C.CFDateGetAbsoluteTime(C.CFDateRef(v)))
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return snapshot.Value{}, errors.New("non-finite CF date")
		}
		if f < -63113904000 || f >= 252423993600 {
			return snapshot.Value{Type: "absolute-date", Value: json.RawMessage(strconv.FormatFloat(f, 'e', -1, 64))}, nil
		}
		sec, frac := math.Modf(f)
		t := time.Unix(int64(sec)+978307200, int64(math.RoundToEven(frac*1e6))*1000).UTC()
		return value("date", t.Format(time.RFC3339Nano))
	case 7:
		a := C.CFArrayRef(v)
		out := make([]snapshot.Value, 0, int(C.CFArrayGetCount(a)))
		for i := C.CFIndex(0); i < C.CFArrayGetCount(a); i++ {
			x, e := encode(C.item(a, i))
			if e != nil {
				return snapshot.Value{}, e
			}
			out = append(out, x)
		}
		return value("array", out)
	case 8:
		d := C.CFDictionaryRef(v)
		n := int(C.CFDictionaryGetCount(d))
		ks := make([]unsafe.Pointer, n)
		vs := make([]unsafe.Pointer, n)
		if n > 0 {
			C.dictitems(d, (*unsafe.Pointer)(unsafe.Pointer(&ks[0])), (*unsafe.Pointer)(unsafe.Pointer(&vs[0])))
		}
		out := map[string]snapshot.Value{}
		for i := 0; i < n; i++ {
			if C.kind(C.CFTypeRef(ks[i])) != 4 {
				return snapshot.Value{}, errors.New("non-string dictionary key")
			}
			k, e := gostr(C.CFStringRef(ks[i]))
			if e != nil {
				return snapshot.Value{}, e
			}
			x, e := encode(C.CFTypeRef(vs[i]))
			if e != nil {
				return snapshot.Value{}, e
			}
			out[k] = x
		}
		return value("dict", out)
	}
	return snapshot.Value{}, errors.New("unsupported CoreFoundation preference type")
}
func decode(v snapshot.Value) (C.CFTypeRef, error) {
	var p C.CFTypeRef
	switch v.Type {
	case "bool":
		var b bool
		if e := json.Unmarshal(v.Value, &b); e != nil {
			return 0, e
		}
		if b {
			p = C.mkbool(1)
		} else {
			p = C.mkbool(0)
		}
	case "int":
		n, e := strconv.ParseInt(string(v.Value), 10, 64)
		if e == nil {
			p = C.mkint(C.int64_t(n))
		} else {
			u, err := strconv.ParseUint(string(v.Value), 10, 64)
			if err != nil {
				return 0, fmt.Errorf("CF integer: %w", e)
			}
			p = makeUnsigned(u)
		}
	case "float":
		var f float64
		if len(v.Value) > 0 && v.Value[0] == '"' {
			var s string
			if e := json.Unmarshal(v.Value, &s); e != nil {
				return 0, e
			}
			switch s {
			case "nan":
				f = math.NaN()
			case "+inf":
				f = math.Inf(1)
			case "-inf":
				f = math.Inf(-1)
			default:
				return 0, errors.New("invalid float marker")
			}
		} else if e := json.Unmarshal(v.Value, &f); e != nil {
			return 0, e
		}
		p = C.mkreal(C.double(f))
	case "string":
		var s string
		if e := json.Unmarshal(v.Value, &s); e != nil {
			return 0, e
		}
		p = C.CFTypeRef(cfstr(s))
	case "data":
		var b []byte
		if e := json.Unmarshal(v.Value, &b); e != nil {
			return 0, e
		}
		var ptr unsafe.Pointer
		if len(b) > 0 {
			ptr = unsafe.Pointer(&b[0])
		}
		p = C.mkdata(ptr, C.CFIndex(len(b)))
	case "date":
		var s string
		if e := json.Unmarshal(v.Value, &s); e != nil {
			return 0, e
		}
		t, e := time.Parse(time.RFC3339Nano, s)
		if e != nil {
			return 0, e
		}
		p = C.mkdate(C.double(float64(t.Unix()-978307200) + float64(t.Nanosecond())/1e9))
	case "absolute-date":
		var f float64
		if e := json.Unmarshal(v.Value, &f); e != nil {
			return 0, e
		}
		if math.IsInf(f, 0) || math.IsNaN(f) {
			return 0, errors.New("non-finite date")
		}
		p = C.mkdate(C.double(f))
	case "array":
		var a []snapshot.Value
		if e := json.Unmarshal(v.Value, &a); e != nil {
			return 0, e
		}
		out := C.mkarray()
		for _, x := range a {
			q, e := decode(x)
			if e != nil {
				C.release(C.CFTypeRef(out))
				return 0, e
			}
			C.append(out, q)
			C.release(q)
		}
		p = C.CFTypeRef(out)
	case "dict":
		var d map[string]snapshot.Value
		if e := json.Unmarshal(v.Value, &d); e != nil {
			return 0, e
		}
		out := C.mkdict()
		for k, x := range d {
			q, e := decode(x)
			if e != nil {
				C.release(C.CFTypeRef(out))
				return 0, e
			}
			key := cfstr(k)
			if key == 0 {
				C.release(q)
				C.release(C.CFTypeRef(out))
				return 0, errors.New("invalid dictionary key")
			}
			C.put(out, key, q)
			C.release(C.CFTypeRef(key))
			C.release(q)
		}
		p = C.CFTypeRef(out)
	default:
		return 0, fmt.Errorf("unsupported preference type %q", v.Type)
	}
	if p == 0 {
		return 0, errors.New("CoreFoundation allocation failed")
	}
	return p, nil
}

// Binary property lists encode integers above MaxInt64 as a 128-bit positive value.
func makeUnsigned(n uint64) C.CFTypeRef {
	b := []byte{0x62, 0x70, 0x6c, 0x69, 0x73, 0x74, 0x30, 0x30, 0x14, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 8, 0, 0, 0, 0, 0, 0, 1, 1, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 25}
	binary.BigEndian.PutUint64(b[17:25], n)
	d := C.CFDataRef(C.mkdata(unsafe.Pointer(&b[0]), C.CFIndex(len(b))))
	if d == 0 {
		return 0
	}
	defer C.release(C.CFTypeRef(d))
	return C.plist_read(d)
}
func unsignedNumber(v C.CFTypeRef) (uint64, error) {
	d := C.plist_write(v)
	if d == 0 {
		return 0, errors.New("cannot encode CF integer")
	}
	defer C.release(C.CFTypeRef(d))
	b := C.GoBytes(unsafe.Pointer(C.CFDataGetBytePtr(d)), C.int(C.CFDataGetLength(d)))
	if len(b) < 25 || string(b[:8]) != "bplist00" || b[8] != 0x14 || binary.BigEndian.Uint64(b[9:17]) != 0 {
		return 0, errors.New("CF integer outside supported 64-bit range")
	}
	return binary.BigEndian.Uint64(b[17:25]), nil
}

func releaseValue(v C.CFTypeRef) { C.release(v) }
