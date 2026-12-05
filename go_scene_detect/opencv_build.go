package goscenedetect

import "fmt"

// OpenCVBuild names a build of OpenCV whose arithmetic the package
// reproduces. PySceneDetect's scores come from OpenCV, and OpenCV does not
// compute the same bytes on every architecture or in every release: its
// AArch64 builds hand colour conversion and resizing to Arm libraries with
// their own rounding. Cuts rarely move, but a score near a threshold can
// fall on the other side.
type OpenCVBuild int

const (
	// OpenCVGeneric is OpenCV's own portable code, which its x86-64 builds
	// run. It is the default.
	OpenCVGeneric OpenCVBuild = iota
	// OpenCV50ARM64 is an AArch64 build of OpenCV 5.0. Against
	// OpenCVGeneric it differs in three places: HSV saturation (Carotene),
	// the bilinear downscale of a frame whose width shrinks by up to 3×
	// (KleidiCV 26.03), and the area resize of the hash detector (fused
	// multiply-add).
	OpenCV50ARM64
	// OpenCV51ARM64 is an AArch64 build of OpenCV 5.1. It differs from
	// OpenCV50ARM64 in the bilinear downscale, which KleidiCV 26.09
	// computes with other arithmetic.
	OpenCV51ARM64
)

var openCVBuildNames = map[OpenCVBuild]string{
	OpenCVGeneric: "generic",
	OpenCV50ARM64: "arm64-5.0",
	OpenCV51ARM64: "arm64-5.1",
}

// String returns the name ParseOpenCVBuild accepts.
func (b OpenCVBuild) String() string {
	if s, ok := openCVBuildNames[b]; ok {
		return s
	}
	return fmt.Sprintf("OpenCVBuild(%d)", int(b))
}

// IsARM64 reports whether b is an AArch64 build. Those share the HSV and
// area-resize arithmetic and differ from each other only in the downscale.
func (b OpenCVBuild) IsARM64() bool { return b == OpenCV50ARM64 || b == OpenCV51ARM64 }

// ParseOpenCVBuild converts "generic", "arm64-5.0" or "arm64-5.1".
func ParseOpenCVBuild(s string) (OpenCVBuild, error) {
	for b, name := range openCVBuildNames {
		if s == name {
			return b, nil
		}
	}
	return OpenCVGeneric, fmt.Errorf("unknown OpenCV build %q (generic, arm64-5.0, arm64-5.1)", s)
}

// OpenCVBuildSetter is implemented by detectors whose results depend on the
// OpenCV build. SceneManager.SetOpenCVBuild passes its setting to them.
type OpenCVBuildSetter interface {
	SetOpenCVBuild(OpenCVBuild)
}
