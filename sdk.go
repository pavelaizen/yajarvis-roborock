package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	r "github.com/portpowered/go-roborock/pkg/roborock"
	rrerrors "github.com/portpowered/go-roborock/pkg/roborockerrors"
	"os"
	"strings"
	"sync"
	"time"
)

type vendor struct {
	prefsLoaded     bool
	movementScope   map[string][]int64
	deniedRooms     map[string][]int64
	scopeInvalid    bool
	countryOverride string
	mu              sync.Mutex
	client          *r.Client
	auth            *r.AuthContext
	login           *r.LoginContext
	devices         map[string]r.Device
	aliases         map[string]string
	roomAliases     map[string]map[string]string
	enableCleaning  bool
}

func loadVendor() (*vendor, error) {
	c, err := r.NewClient()
	if err != nil {
		return nil, errors.New("cannot create Roborock client")
	}
	v := &vendor{client: c, devices: map[string]r.Device{}, aliases: map[string]string{}, roomAliases: map[string]map[string]string{}}
	if buf, e := os.ReadFile("account.json"); e == nil {
		var a r.AuthContext
		if json.Unmarshal(buf, &a) == nil && a.Token != "" {
			v.auth = &a
		}
	}
	return v, nil
}
func savePrivate(path string, x any) error {
	b, e := json.MarshalIndent(x, "", "  ")
	if e != nil {
		return e
	}
	tmp, e := os.CreateTemp(".", ".private-*")
	if e != nil {
		return e
	}
	n := tmp.Name()
	defer os.Remove(n)
	if _, e = tmp.Write(b); e != nil {
		tmp.Close()
		return e
	}
	if e = tmp.Sync(); e != nil {
		tmp.Close()
		return e
	}
	if e = tmp.Close(); e != nil {
		return e
	}
	return os.Rename(n, path)
}
func shortID(id string) string {
	h := sha256.Sum256([]byte(id))
	return "rr-" + hex.EncodeToString(h[:8])
}
func (v *vendor) configured(settings map[string]any) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.enableCleaning, _ = settings["enable_cleaning"].(bool)
	v.countryOverride, _ = settings["country_override"].(string)
	v.loadPreferencesLocked(settings)
}
func (v *vendor) requestCode(ctx context.Context, email string) error {
	if !strings.Contains(email, "@") || len(email) > 254 {
		return errors.New("enter a valid Roborock email")
	}
	id := make([]byte, 16)
	if _, e := rand.Read(id); e != nil {
		return errors.New("cannot create login identity")
	}
	l, e := v.client.ResolveLogin(ctx, r.ResolveLoginRequest{Email: email, DeviceIdentifier: hex.EncodeToString(id)})
	if e != nil {
		return errors.New("Roborock region lookup failed")
	}
	v.mu.Lock()
	country := v.countryOverride
	v.mu.Unlock()
	if e = completeCountry(&l, country); e != nil {
		return e
	}
	result, e := v.client.RequestLoginCode(ctx, r.LoginCodeRequest{Login: l})
	if e != nil || !result.Accepted {
		return errors.New("Roborock rejected code request")
	}
	v.mu.Lock()
	v.login = &l
	v.mu.Unlock()
	return nil
}
func (v *vendor) loginCode(ctx context.Context, code string) error {
	v.mu.Lock()
	l := v.login
	v.mu.Unlock()
	if l == nil {
		return errors.New("request an email code first")
	}
	if len(code) < 4 || len(code) > 10 {
		return errors.New("invalid verification code")
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return errors.New("invalid verification code")
		}
	}
	a, e := v.client.LoginWithCode(ctx, r.LoginWithCodeRequest{Login: *l, Code: code})
	if e != nil {
		var typed *rrerrors.Error
		if errors.As(e, &typed) {
			return fmt.Errorf("Roborock sign-in failed (%s, code %d)", typed.Kind, typed.Code)
		}
		return errors.New("Roborock sign-in failed")
	}
	if a.Auth.Token == "" {
		return errors.New("Roborock sign-in returned no token")
	}
	if e = savePrivate("account.json", a.Auth); e != nil {
		return errors.New("could not save account")
	}
	v.mu.Lock()
	v.auth = &a.Auth
	v.login = nil
	v.devices = map[string]r.Device{}
	v.mu.Unlock()
	return nil
}
func (v *vendor) disconnectAccount() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if e := os.Remove("account.json"); e != nil && !os.IsNotExist(e) {
		return errors.New("Не удалось удалить локальную сессию Roborock")
	}
	v.auth = nil
	v.login = nil
	v.devices = map[string]r.Device{}
	return nil
}
func (v *vendor) account() (r.AuthContext, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.auth == nil {
		return r.AuthContext{}, errors.New("sign in through plugin settings")
	}
	return *v.auth, nil
}
func (v *vendor) discover(ctx context.Context) ([]DeviceInfo, error) {
	a, e := v.account()
	if e != nil {
		return nil, e
	}
	list, e := v.client.ListDevices(ctx, r.AccountRequest{Auth: a})
	if e != nil {
		return nil, errors.New("Roborock discovery failed")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.devices = map[string]r.Device{}
	out := []DeviceInfo{}
	for _, d := range list.Devices {
		if d.Protocol != r.ProtocolV1 || d.Family == nil || *d.Family != r.FamilyV1Vacuum {
			continue
		}
		id := shortID(d.ID)
		v.devices[id] = d
		name := d.Name
		if n := v.aliases[id]; n != "" {
			name = n
		}
		out = append(out, DeviceInfo{ID: id, Name: name, Model: d.Model})
	}
	return out, nil
}
func (v *vendor) open(ctx context.Context, id string) (*r.DeviceSession, error) {
	a, e := v.account()
	if e != nil {
		return nil, e
	}
	v.mu.Lock()
	d, ok := v.devices[id]
	v.mu.Unlock()
	if !ok {
		return nil, errors.New("discover robots again before using this ID")
	}
	s, e := v.client.OpenDevice(ctx, r.OpenDeviceRequest{Auth: a, DeviceID: d.ID, LocalKey: d.LocalKey, Protocol: d.Protocol})
	if e != nil {
		return nil, errors.New("cannot connect to robot")
	}
	return s, nil
}
func (v *vendor) rooms(ctx context.Context, id string) (DeviceInfo, error) {
	s, e := v.open(ctx, id)
	if e != nil {
		return DeviceInfo{}, e
	}
	defer s.Close()
	return v.sessionRooms(ctx, id, s)
}
func (v *vendor) sessionRooms(ctx context.Context, id string, s *r.DeviceSession) (DeviceInfo, error) {
	named, e := s.GetRooms(ctx, r.EmptyRequest{})
	if e != nil {
		return DeviceInfo{}, errors.New("could not read room mapping")
	}
	// Active physical map may contain unnamed segments not present in the cloud directory.
	// Only IDs actually on the active map are accepted when the map is available.
	actual, e := s.GetMap(ctx, r.GetMapRequest{})
	if e != nil {
		return DeviceInfo{}, errors.New("could not verify active map")
	}
	names := map[int64]string{}
	for _, rm := range named.Rooms {
		if rm.Name != nil {
			names[rm.SegmentID] = *rm.Name
		}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	d := v.devices[id]
	name := d.Name
	if n := v.aliases[id]; n != "" {
		name = n
	}
	out := DeviceInfo{ID: id, Name: name, Model: d.Model}
	seen := map[int64]bool{}
	for _, rm := range actual.Rooms {
		if rm.Id == nil || *rm.Id <= 0 || seen[*rm.Id] {
			continue
		}
		n := *rm.Id
		seen[n] = true
		label := names[n]
		if label == "" && rm.Name != nil {
			label = *rm.Name
		}
		if alias := v.roomAliases[id][fmt.Sprint(n)]; alias != "" {
			label = alias
		}
		if label == "" {
			label = fmt.Sprintf("Комната %d (без названия)", n)
		}
		out.Rooms = append(out.Rooms, Room{ID: n, Name: label})
	}
	if len(out.Rooms) == 0 {
		return DeviceInfo{}, errors.New("active map has no identifiable rooms")
	}
	return out, nil
}
func getSnap(ctx context.Context, s *r.DeviceSession) (snapshot, r.Status, error) {
	st, e := s.GetStatus(ctx, r.EmptyRequest{})
	if e != nil || st.State == nil {
		return snapshot{}, st, errors.New("cannot verify robot status")
	}
	docked := *st.State == r.DeviceStateCharging || *st.State == r.DeviceStateChargingComplete
	active := st.InCleaning != nil && *st.InCleaning != r.CleaningStateComplete
	active = active || *st.State == r.DeviceStateCleaning || *st.State == r.DeviceStateSegmentCleaning || *st.State == r.DeviceStateSegmentMopping || *st.State == r.DeviceStateSegmentCleanMopCleaning || *st.State == r.DeviceStateSegmentCleanMopMopping || *st.State == r.DeviceStateCleanMopCleaning || *st.State == r.DeviceStateCleanMopMopping
	ok := st.ErrorCode != nil && *st.ErrorCode == r.DeviceErrorCodeNone
	return snapshot{Docked: docked, Active: active, Paused: *st.State == r.DeviceStatePaused, ErrorFree: ok, Battery: st.Battery}, st, nil
}
func lastRecord(ctx context.Context, s *r.DeviceSession) (record, error) {
	sum, e := s.GetCleaningSummary(ctx, r.EmptyRequest{})
	if e != nil || sum.Records == nil || len(*sum.Records) == 0 {
		return record{}, errors.New("no cleaning record")
	}
	ids := *sum.Records
	out, e := s.GetCleanRecord(ctx, r.CleanRecordRequest{RecordId: ids[0]})
	if e != nil || len(out.Records) == 0 {
		return record{}, errors.New("could not verify cleaning history")
	}
	x := out.Records[0]
	if x.Begin == nil || x.End == nil || x.Complete == nil || x.CleanType == nil {
		return record{}, errors.New("incomplete record")
	}
	ok := *x.Complete == 1 && (x.Error == nil || *x.Error == 0)
	if x.FinishReason != nil {
		f := *x.FinishReason
		ok = ok && (f == r.CleanFinishReasonFinishedCleaning || f == r.CleanFinishReasonFinishedCleaning2 || f == r.CleanFinishReasonFinishedCleaning3 || f == r.CleanFinishReasonFinishedCleaning4 || f == r.CleanFinishReasonFinishedClenaing5)
	}
	return record{Begin: *x.Begin, End: *x.End, Complete: ok, CleanType: int64(*x.CleanType)}, nil
}
func setMode(ctx context.Context, s *r.DeviceSession, mode string, st r.Status) error {
	fan := r.FanSpeedBalanced
	water := r.WaterModeMedium
	if mode == "vacuum" {
		fan = r.FanSpeedMax
		water = r.WaterModeOff
	}
	if mode == "mop" {
		fan = r.FanSpeedOff
	}
	var mop *r.MopMode
	if st.MopMode != nil {
		m := r.MopModeStandard
		mop = &m
	}
	ack, e := s.SetCleanMotorMode(ctx, r.SetCleanMotorModeRequest{FanSpeed: fan, WaterMode: water, MopMode: mop})
	if e != nil || !ack.Acknowledged {
		return errors.New("robot did not accept cleaning mode")
	}
	for n := 0; n < 5; n++ {
		if e = waitCtx(ctx, 2*time.Second); e != nil {
			return e
		}
		_, s2, e := getSnap(ctx, s)
		if e == nil && s2.FanPower != nil && s2.WaterBoxMode != nil && *s2.FanPower == fan && *s2.WaterBoxMode == water {
			return nil
		}
	}
	return errors.New("robot did not confirm cleaning mode")
}
func waitCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (v *vendor) cleaningEnabled() bool { v.mu.Lock(); defer v.mu.Unlock(); return v.enableCleaning }

func completeCountry(l *r.LoginContext, override string) error {
	if l.Country != "" && l.CountryCode != "" {
		return nil
	}
	l.CountryCode = strings.TrimPrefix(strings.TrimSpace(l.CountryCode), "+")
	if l.CountryCode == "" {
		return errors.New("Roborock did not return a calling code")
	}
	if l.Country == "" {
		country := strings.ToUpper(strings.TrimSpace(override))
		if country == "" && l.CountryCode == "972" {
			country = "IL"
		}
		if len(country) != 2 || country[0] < "A"[0] || country[0] > "Z"[0] || country[1] < "A"[0] || country[1] > "Z"[0] {
			return errors.New("Set account country (two-letter ISO code) in settings before sign-in")
		}
		l.Country = country
	}
	return nil
}

func (v *vendor) checkScope(steps []Step) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.enableCleaning {
		return errors.New("movement disabled")
	}
	if v.scopeInvalid {
		return errors.New("invalid movement scope: refusing to move")
	}
	if err := validateScope(steps, v.movementScope); err != nil {
		return err
	}
	for _, step := range steps {
		denied := v.deniedRooms[step.Robot]
		if len(denied) == 0 {
			continue
		}
		if step.All || len(step.Rooms) == 0 {
			return errors.New("full-map cleaning disabled: excluded rooms exist; choose allowed rooms explicitly")
		}
		for _, room := range step.Rooms {
			for _, id := range denied {
				if id == room {
					return fmt.Errorf("room %d is excluded from cleaning", id)
				}
			}
		}
	}
	return nil
}
