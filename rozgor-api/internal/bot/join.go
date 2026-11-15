package bot

import (
	"context"
	"errors"
	"strings"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/household"
)

// InviteService is the part of household.Service the bot needs to accept invites.
type InviteService interface {
	PreviewInvite(ctx context.Context, token string, telegramID int64) (household.InvitePreview, error)
	AcceptInvite(ctx context.Context, token string, tg auth.TelegramUser) (household.InvitePreview, error)
}

// Callback data of the invite prompt:
//
//	"ja:<token>"  join
//	"jc:<token>"  decline (nothing is written)
const (
	cbJoin        = "ja:"
	cbJoinDecline = "jc:"
)

var roleKeys = map[string]string{
	"owner": msgRoleOwner, "adult": msgRoleAdult, "child": msgRoleChild, "viewer": msgRoleViewer, "proxy": msgRoleProxy,
}

func roleName(locale, role string) string {
	if k, ok := roleKeys[role]; ok {
		return T(locale, k)
	}
	return role
}

// inviteErrorText maps an invite outcome to its text; ok is false for
// unexpected errors (internal error text, and the error is reported).
func inviteErrorText(locale string, err error) (string, bool) {
	switch {
	case errors.Is(err, household.ErrInviteNotFound):
		return T(locale, msgInviteNotFound), true
	case errors.Is(err, household.ErrInviteExpired):
		return T(locale, msgInviteExpired), true
	case errors.Is(err, household.ErrInviteRevoked):
		return T(locale, msgInviteRevoked), true
	case errors.Is(err, household.ErrInviteUsedUp):
		return T(locale, msgInviteUsedUp), true
	case errors.Is(err, household.ErrAlreadyMember):
		return T(locale, msgAlreadyMember), true
	case errors.Is(err, auth.ErrBlocked):
		return T(locale, msgUserBlocked), true
	case errors.Is(err, access.ErrLimitReached):
		return T(locale, msgHouseholdFull), true
	}
	return T(locale, msgInternalError), false
}

// startJoin handles "/start join_<token>": the household name and role with
// "Qoʻshilish" / "Bekor qilish" buttons, or why the invite cannot be used.
func startJoin(ctx context.Context, svc InviteService, locale, token string, telegramID int64) (reply, error) {
	if token == "" || len(cbJoin+token) > maxCallbackData {
		return reply{Text: T(locale, msgInviteNotFound)}, nil
	}
	p, err := svc.PreviewInvite(ctx, token, telegramID)
	if err != nil {
		text, known := inviteErrorText(locale, err)
		if known {
			return reply{Text: text}, nil
		}
		return reply{Text: text}, err
	}
	text := T(locale, msgJoinPrompt, p.HouseholdName, roleName(locale, p.Role))
	switch {
	case p.Role == access.RoleChild && p.MemberName != "":
		text = T(locale, msgJoinPromptChildM, p.HouseholdName, p.MemberName)
	case p.Role == access.RoleChild:
		// 6-bosqich: what a child will see, in friendly words.
		text = T(locale, msgJoinPromptChild, p.HouseholdName)
	case p.MemberName != "":
		text = T(locale, msgJoinPromptMember, p.HouseholdName, roleName(locale, p.Role), p.MemberName)
	}
	return reply{Text: text, Markup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
		{Text: T(locale, msgJoinButton), CallbackData: cbJoin + token},
		{Text: T(locale, msgRejectButton), CallbackData: cbJoinDecline + token},
	}}}}, nil
}

// decideJoin applies a press on the invite prompt and returns the text that
// replaces it. ok is false for callback data that is not an invite callback.
func decideJoin(ctx context.Context, svc InviteService, locale, data string, from auth.TelegramUser) (text string, ok bool, err error) {
	text, _, ok, err = decideJoinAs(ctx, svc, locale, data, from)
	return text, ok, err
}

// decideJoinAs is decideJoin that also returns the role joined with ("" when
// nothing was joined). A child is welcomed with what its wallet is and how
// to note spending.
func decideJoinAs(ctx context.Context, svc InviteService, locale, data string, from auth.TelegramUser) (text, role string, ok bool, err error) {
	switch {
	case strings.HasPrefix(data, cbJoinDecline) && len(data) > len(cbJoinDecline):
		return T(locale, msgJoinDeclined), "", true, nil
	case strings.HasPrefix(data, cbJoin) && len(data) > len(cbJoin):
		p, err := svc.AcceptInvite(ctx, strings.TrimPrefix(data, cbJoin), from)
		if err != nil {
			text, known := inviteErrorText(locale, err)
			if known {
				return text, "", true, nil
			}
			return text, "", true, err
		}
		if p.Role == access.RoleChild {
			return T(locale, msgJoinWelcomeChild, p.HouseholdName), p.Role, true, nil
		}
		return T(locale, msgJoinAccepted, p.HouseholdName), p.Role, true, nil
	}
	return "", "", false, nil
}
