package backend

// r2Scheme starts a FILES_LOCATION that names a Cloudflare R2 bucket (r2://<bucket>).
const r2Scheme = "r2://"

// errFilesNotAFolder: FILES_LOCATION must name a folder that exists.
const errFilesNotAFolder = "appkit: FILES_LOCATION is not a folder that exists on this machine; create it or fix the path:"
