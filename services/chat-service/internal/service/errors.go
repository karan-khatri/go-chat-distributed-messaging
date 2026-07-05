package service

import "errors"

var (
	ErrMessageNotFound      = errors.New("message not found")
	ErrNotMessageSender     = errors.New("you can only edit your own messages")
	ErrMessageDeleted       = errors.New("cannot edit a deleted message")
	ErrNotMessageOwner      = errors.New("you can only delete your own messages")
	ErrNotParticipant       = errors.New("you are not a participant in this conversation")
	ErrTargetNotParticipant = errors.New("target user is not a participant in this conversation")
	ErrGroupTooLarge       = errors.New("group conversations are limited to 256 participants")
	ErrInvalidParticipants = errors.New("one or more participants do not exist")
)
