package goscenedetect

// OpenCVBuild names a build of OpenCV whose arithmetic the package
// reproduces. PySceneDetect's scores come from OpenCV, and OpenCV does not
// compute the same bytes on every architecture: its AArch64 builds hand
// colour conversion and resizing to Arm libraries with their own rounding.
// Cuts rarely move, but a score near a threshold can fall on the other side.
type OpenCVBuild int

const (
	// OpenCVGeneric is OpenCV's own portable code, which its x86-64 builds
	// run. It is the default.
	OpenCVGeneric OpenCVBuild = iota
	// OpenCVARM64 is an AArch64 build of OpenCV 5.0. Against OpenCVGeneric
	// it differs in three places: HSV saturation (Carotene), the bilinear
	// downscale of a frame whose width shrinks by up to 3× (KleidiCV 26.03),
	// and the area resize of the hash detector (fused multiply-add).
	OpenCVARM64
)

// OpenCVBuildSetter is implemented by detectors whose results depend on the
// OpenCV build. SceneManager.SetOpenCVBuild passes its setting to them.
type OpenCVBuildSetter interface {
	SetOpenCVBuild(OpenCVBuild)
}
