package app

import (
	"errors"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ringo/internal/music"
)

const subCacheTTL = 10 * time.Minute

type subState struct {
	loading   bool
	checkedAt time.Time
	sub       *music.SubscriptionStatus
	err       string
}

type deviceSlotsState struct {
	accountID        string
	accountName      string
	loading          bool
	removingGUID     string
	reauthRequired   bool
	reopenAfterLogin bool
	err              string
	list             *music.DeviceSlotList
}

func (l *library) accountManager() music.AccountManager {
	mgr, _ := l.src.(music.AccountManager)
	return mgr
}

// prefillCurrentAppleID pre-fills the Apple ID field in the sign-in form when
// the current account's session expires so re-authentication only needs a
// password and 2FA code.
func (a *app) prefillCurrentAppleID() {
	lib := a.library
	if lib.account == nil {
		return
	}
	sw := lib.switcher()
	if sw == nil {
		return
	}
	if fields, err := sw.FieldsOfAccount(lib.account.ID); err == nil && strings.TrimSpace(fields.AppleID) != "" {
		a.adding.ensure()
		a.adding.appleID.Set(strings.TrimSpace(fields.AppleID))
		bump(a.addingRev)
	}
}

// loadSubscription lazily queries Apple Music subscription status for choiceID
// at most once per subCacheTTL.
func (a *app) loadSubscription(choiceID string, force bool) {
	lib := a.library
	mgr := lib.accountManager()
	if mgr == nil || strings.TrimSpace(choiceID) == "" {
		return
	}
	if lib.subs == nil {
		lib.subs = map[string]*subState{}
	}
	st := lib.subs[choiceID]
	if st == nil {
		st = &subState{}
		lib.subs[choiceID] = st
	}
	if st.loading {
		return
	}
	if !force && !st.checkedAt.IsZero() && time.Since(st.checkedAt) < subCacheTTL {
		return
	}
	st.loading = true
	go func() {
		got, err := mgr.SubscriptionStatus(choiceID)
		a.post(func() {
			st.loading = false
			st.checkedAt = time.Now()
			if err != nil {
				st.err = errText(err)
			} else {
				st.sub = got
				st.err = ""
			}
			a.bumpAccount()
		})
	}()
}

func subscriptionBadgeText(st *subState) string {
	if st == nil || st.sub == nil || st.sub.Active == nil {
		return ""
	}
	if *st.sub.Active {
		return T("Subscribed")
	}
	if strings.EqualFold(st.sub.State, "restricted") {
		return T("Account Restricted")
	}
	if strings.EqualFold(st.sub.State, "expired") {
		return T("Subscription Expired")
	}
	return T("No Subscription")
}

// openDeviceSlots opens Settings -> Authorized Devices for choiceID and loads
// its bound remote device slots.
func (a *app) openDeviceSlots(choiceID, name string) {
	lib := a.library
	if strings.TrimSpace(name) == "" {
		name = T("Apple Account")
	}
	lib.devices = deviceSlotsState{
		accountID:   choiceID,
		accountName: name,
	}
	a.settingsPage.Set("devices")
	a.settingsQuery.Set("")
	a.openSettings()
	a.refreshDeviceSlots()
	a.bumpAccount()
}

func (a *app) refreshDeviceSlots() {
	lib := a.library
	mgr := lib.accountManager()
	id := lib.devices.accountID
	if mgr == nil || id == "" || lib.devices.loading {
		return
	}
	lib.devices.loading = true
	lib.devices.reauthRequired = false
	lib.devices.err = ""
	a.bumpAccount()
	go func() {
		list, err := mgr.ListDeviceSlots(id)
		a.post(func() {
			if lib.devices.accountID != id {
				return
			}
			lib.devices.loading = false
			if err != nil {
				lib.devices.reauthRequired = errors.Is(err, music.ErrReauthRequired) || errors.Is(err, music.ErrSignIn)
				lib.devices.err = errText(err)
			} else {
				lib.devices.list = list
			}
			a.bumpAccount()
		})
	}()
}

func (a *app) removeDeviceSlot(guid, title string) {
	lib := a.library
	mgr := lib.accountManager()
	id := lib.devices.accountID
	if mgr == nil || id == "" || guid == "" || lib.devices.removingGUID != "" {
		return
	}
	lib.devices.removingGUID = guid
	lib.devices.reauthRequired = false
	lib.devices.err = ""
	a.bumpAccount()
	go func() {
		err := mgr.RemoveDeviceSlot(id, guid)
		a.post(func() {
			if lib.devices.accountID != id {
				return
			}
			lib.devices.removingGUID = ""
			if err != nil {
				lib.devices.reauthRequired = errors.Is(err, music.ErrReauthRequired) || errors.Is(err, music.ErrSignIn)
				lib.devices.err = errText(err)
				a.showToast(Tf("Couldn't unbind device: %s", lib.devices.err))
				a.bumpAccount()
				return
			}
			if title == "" {
				title = guid
			}
			a.showToast(Tf("Unbound device %s", title))
			a.refreshDeviceSlots()
		})
	}()
}

func (a *app) reauthForDeviceSlots() {
	lib := a.library
	id := lib.devices.accountID
	lib.devices.reopenAfterLogin = id != ""
	a.openAddAccount()
	if sw := lib.switcher(); sw != nil && id != "" {
		if fields, err := sw.FieldsOfAccount(id); err == nil && strings.TrimSpace(fields.AppleID) != "" {
			a.adding.ensure()
			a.adding.appleID.Set(strings.TrimSpace(fields.AppleID))
			bump(a.addingRev)
		}
	}
}

// deviceSlotsGroups is the hidden Settings -> Authorized Devices page.
func (a *app) deviceSlotsGroups(p palette) []settingsGroup {
	ds := a.library.devices
	title := Tf("Authorized Devices — %s", ds.accountName)
	return []settingsGroup{{"", func(row settingsRow, block settingsBlock) {
		block(title, func() {
			ui.Column().Key("device-slots-page").Style(s.Padding(14, 16), s.Gap(12)).Children(func() {
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Button(T("Back")).Key("back").OnClick(func() {
						a.settingsPage.Set("account")
						a.bumpAccount()
					})
					ui.Text(title).Style(s.FontSize(14), s.FontWeight(600), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
					ui.Button(T("Refresh")).Key("refresh-devices").Disabled(ds.loading || ds.removingGUID != "").OnClick(func() {
						a.refreshDeviceSlots()
					})
				})
				if ds.list != nil {
					ui.Text(fmt.Sprintf("%d / %d", ds.list.Total, ds.list.Limit)+" · "+T("Unbind unused devices to free Apple ID slots.")).
						Style(s.FontSize(12), s.TextColor(p.muted), s.LineHeight(1.4))
				}
				if ds.err != "" {
					ui.Text(ds.err).Style(s.FontSize(12), s.TextColor(p.accent), s.LineHeight(1.4))
				}
				if ds.reauthRequired {
					ui.Row().Style(s.Gap(8)).Children(func() {
						ui.PrimaryButton(T("Re-authenticate…")).Key("reauth-devices").OnClick(func() {
							a.reauthForDeviceSlots()
						})
					})
				}
				switch {
				case ds.loading && ds.list == nil:
					ui.Text(T("Loading devices…")).Style(s.FontSize(13), s.TextColor(p.muted))
				case ds.list != nil && len(ds.list.Slots) == 0:
					ui.Text(T("No bound devices reported.")).Style(s.FontSize(13), s.TextColor(p.muted))
				case ds.list != nil:
					ui.Column().Style(s.Gap(8)).Children(func() {
						for _, slot := range ds.list.Slots {
							sl := slot
							a.deviceSlotCard(p, sl, ds.removingGUID)
						}
					})
				}
			})
		})
	}}}
}

func (a *app) deviceSlotCard(p palette, sl music.DeviceSlot, removingGUID string) {
	title := strings.TrimSpace(sl.DeviceName)
	if title == "" {
		title = strings.TrimSpace(sl.ProductName)
	}
	if title == "" {
		title = sl.GUID
	}
	var meta []string
	if sl.ProductName != "" && !strings.EqualFold(sl.ProductName, title) {
		meta = append(meta, sl.ProductName)
	}
	if sl.RegisterDate != "" {
		meta = append(meta, sl.RegisterDate)
	}
	if len(meta) == 0 {
		meta = append(meta, sl.GUID)
	}
	ui.Row().Key("slot:"+sl.GUID).Style(
		s.Padding(10, 12), s.Gap(10), s.Align(s.Center),
		s.Radius(8), s.BorderWidth(1), s.BorderColor(p.hairline),
	).Children(func() {
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(title).Style(s.FontSize(13), s.FontWeight(500), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				if sl.IsCurrentDevice {
					regionBadge(p, T("This Device"))
				}
				if !sl.Removable {
					lockLabel := T("Locked")
					if sl.DaysRemaining != "" {
						lockLabel = Tf("Locked (%s d)", sl.DaysRemaining)
					}
					regionBadge(p, lockLabel)
				}
			})
			ui.Text(strings.Join(meta, " · ")).Style(s.FontSize(11.5), s.TextColor(p.muted), s.SingleLine(true))
		})
		if sl.Removable {
			label := T("Unbind")
			if removingGUID == sl.GUID {
				label = T("Unbinding…")
			}
			ui.Button(label).Key("unbind:" + sl.GUID).Disabled(removingGUID != "").OnClick(func() {
				a.removeDeviceSlot(sl.GUID, title)
			})
		}
	})
}
