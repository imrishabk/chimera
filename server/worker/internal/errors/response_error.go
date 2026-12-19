package errors

var (
	// Default
	ErrInvalidBody  = &BadRequestError{"invalid body"}
	ErrInvalidParam = &BadRequestError{"invalid parameter"}
	ErrInvalidQuery = &BadRequestError{"invalid query"}

	// Request body limits
	ErrBodyTooLarge = &PayloadTooLargeError{"request body too large"}

	// User
	ErrUserNotFound      = &NotFoundError{"user not found"}
	ErrInvalidUser       = &BadRequestError{"invalid user"}
	ErrDuplicateUsername = &ConflictError{"username already taken"}
	ErrDuplicateEmail    = &ConflictError{"email already registered"}
	ErrDuplicateUser     = &ConflictError{"user with that login already exists"}
	ErrIncorrectPassword = &UnauthorizedError{"incorrect password"}
	// Deliberately identical for unknown users and wrong passwords.
	ErrInvalidCredentials = &UnauthorizedError{"invalid username or password"}
	ErrSamePassword       = &BadRequestError{"old and new password cannot be same"}
	ErrForbidden          = &ForbiddenError{"forbidden"}
	ErrPasswordRequired   = &BadRequestError{"enter your current password to continue"}
	ErrAccountCleanup     = &BadGatewayError{"could not remove all of your data from AI Core; nothing was deleted. Try again shortly"}

	// Session
	ErrInvalidSession    = &BadRequestError{"invalid session"}
	ErrSessionNotFound   = &NotFoundError{"session not found"}
	ErrEmptyTitle        = &BadRequestError{"title cannot be empty"}
	ErrAICoreUnavailable = &ServiceUnavailableError{"AI Core is unavailable; nothing was deleted. Try again shortly"}

	// Token
	ErrTokenNotFound = &UnauthorizedError{"session token not found"}
	ErrInvalidToken  = &UnauthorizedError{"invalid token"}
	ErrExpiredToken  = &UnauthorizedError{"token expired"}

	// Ingestion
	ErrFailedIngestRequest        = &BadGatewayError{"failed to send request to ingestion service"}
	ErrInvalidJobParam            = &BadRequestError{"invalid job parameter"}
	ErrIngestionSeviceUnavailable = &ServiceUnavailableError{"ingestion job tracking not available"}

	// Agents (spec 10)
	ErrRunNotFound      = &NotFoundError{"run not found"}
	ErrArtifactNotFound = &NotFoundError{"artifact not found"}
	ErrScheduleNotFound = &NotFoundError{"schedule not found"}
	ErrRunFinished      = &ConflictError{"this run has already finished"}
	ErrInvalidCron      = &BadRequestError{"cron must be a standard 5-field expression (e.g. \"0 8 * * 1-5\") at most once per 15 minutes"}
	ErrInvalidTimezone  = &BadRequestError{"unknown timezone; use an IANA name such as Europe/London"}
	ErrRunQueueFull     = &ServiceUnavailableError{"too many research runs in progress; try again shortly"}
	ErrAgentsDisabled   = &ServiceUnavailableError{"research runs are unavailable: AI Core is not connected"}

	// IngestionJob
	ErrIngestionJobNotFound = &NotFoundError{"ingestion job not found"}
	ErrDuplicateIngestJob   = &ConflictError{"identical content already ingested in this session"}
	ErrJobStillRunning      = &ConflictError{"this job is still running; delete it once it finishes"}

	// Upload ingestion
	ErrInvalidUpload    = &BadRequestError{"invalid upload: session_id and at least one file are required"}
	ErrTooManyFiles     = &BadRequestError{"too many files in upload"}
	ErrFileTooLarge     = &PayloadTooLargeError{"file exceeds per-file size limit"}
	ErrRequestTooLarge  = &PayloadTooLargeError{"upload exceeds total request size limit"}
	ErrUnsupportedFile  = &BadRequestError{"unsupported file type"}
	ErrUploadQueueFull  = &ServiceUnavailableError{"ingestion queue full, try again later"}
	ErrURLFetchDisabled = &BadRequestError{"url fetch disabled"}
)
