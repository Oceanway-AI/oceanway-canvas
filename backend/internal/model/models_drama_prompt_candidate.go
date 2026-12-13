package model

// A candidate uses the original drama text queue but never owns the live prompt
// slot. Keeping a distinct kind prevents ordinary prompt status updates.
const DramaJobPromptCandidate = "prompt_candidate"
