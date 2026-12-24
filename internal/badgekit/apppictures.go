package badgekit

// The apps on the plug-in's page: BadgARR draws the picture Silo's apps show
// in place of a title's logo, for one of this Silo's own titles. The website
// has the choices and the drawing, the plug-in the title and Silo's images,
// so it asks twice at its sync link + "/app": first which images it takes,
// then, with them, for the pictures.

// AppRequest is a title to draw. Images is nil the first time.
type AppRequest struct {
	Screens []string `json:"screens"` // of AppScreens
	// Title is the title's details as Silo gives them, without its cast;
	// Overlays is Silo's poster badge settings as they are stored. Both are
	// JSON in a string: a web firewall in front of BadgARR (CrowdSec's
	// AppSec) refuses a body with more than about a thousand fields.
	Title    string `json:"title"`
	Overlays string `json:"overlays,omitempty"`
	// Logo and Images (by their names in Silo's library) are data: URIs. One
	// that could not be had is left out.
	Logo   string            `json:"logo,omitempty"`
	Images map[string]string `json:"images,omitempty"`
}

// AppPictures is the answer: On is false when badges in Silo's apps are
// turned off, Need lists the images to send, and Pictures holds a PNG as a
// data: URI for each screen. Without Pictures the apps show Silo's own page.
type AppPictures struct {
	On       bool              `json:"on"`
	Need     []string          `json:"need,omitempty"`
	Pictures map[string]string `json:"pictures,omitempty"`
}

// AppScreens are the screens to draw for.
var AppScreens = []string{"phone", "mac", "tv"}

// MaxAppRequest is the most bytes of an AppRequest.
const MaxAppRequest = 8 << 20
