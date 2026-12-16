package secret

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meijia115/2027vpshub/internal/core/errs"
)

// createExclusive 是测试用的"只在不存在时创建"实现（真实程序里用 safefile.CreateAtomic）。
func createExclusive(path string, data []byte, perm fs.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func TestRedact(t *testing.T) {
	long := "FAKE_SECRET_redact_long_value"
	inner := "FAKE_SECRET_redact"
	RegisterRedact(inner)
	RegisterRedact(long)
	RegisterRedact(long) // 重复登记不出错
	got := Redact("a=" + long + " b=" + inner + " c=plain")
	if strings.Contains(got, "FAKE_SECRET_") {
		t.Fatalf("打码后还能看到秘密：%q", got)
	}
	if got != "a=****** b=****** c=plain" {
		t.Fatalf("长的值应该整段打码，不留半截：%q", got)
	}
	if Redact("") != "" {
		t.Fatal("空文字应该原样返回")
	}
}

func TestRedactSkipsShortValues(t *testing.T) {
	RegisterRedact("abcde")
	RegisterRedact("密码五个字")
	if got := Redact("abcde 密码五个字"); got != "abcde 密码五个字" {
		t.Fatalf("少于 6 个字符的值不应该被登记打码：%q", got)
	}
}

func TestRedactBeforeAnyRegistration(t *testing.T) {
	redactMu.Lock()
	saved, savedDirty := redactRepl, redactDirty
	redactRepl, redactDirty = nil, false
	redactMu.Unlock()
	defer func() {
		redactMu.Lock()
		redactRepl, redactDirty = saved, savedDirty
		redactMu.Unlock()
	}()
	if got := Redact("FAKE_SECRET_x"); got != "FAKE_SECRET_x" {
		t.Fatalf("还没有登记时应该原样返回：%q", got)
	}
}

// 宪法第 23 条：登记过的秘密要一直打码。登记很多条以后，最早登记的也不能被丢掉；
// 同一个值重复登记不会让名单变长，名单条数只等于不同秘密的个数。
func TestRedactRegistryKeepsAll(t *testing.T) {
	redactMu.Lock()
	savedVals, savedSet, savedRepl, savedDirty := redactVals, redactSet, redactRepl, redactDirty
	redactVals, redactSet, redactRepl, redactDirty = nil, map[string]bool{}, nil, false
	redactMu.Unlock()
	defer func() {
		redactMu.Lock()
		redactVals, redactSet, redactRepl, redactDirty = savedVals, savedSet, savedRepl, savedDirty
		redactMu.Unlock()
	}()
	first := "FAKE_SECRET_keep_first"
	RegisterRedact(first)
	if Redact(first) != Mask {
		t.Fatal("刚登记的值应该被打码")
	}
	// 5000 条，超过第 1 轮代码里"满 4096 条丢最早一条"的上限。
	const total = 5000
	for i := 0; i < total; i++ {
		RegisterRedact("FAKE_SECRET_keep_" + strconv.Itoa(i))
	}
	for i := 0; i < total; i++ {
		RegisterRedact("FAKE_SECRET_keep_" + strconv.Itoa(i))
	}
	RegisterRedact(first)
	redactMu.RLock()
	n, m := len(redactVals), len(redactSet)
	redactMu.RUnlock()
	if n != total+1 || m != total+1 {
		t.Fatalf("登记表应该正好 %d 条（不丢、不重复），实际 %d 条、去重表 %d 条", total+1, n, m)
	}
	if Redact(first) != Mask {
		t.Fatal("最早登记的秘密也必须一直打码")
	}
	last := "FAKE_SECRET_keep_" + strconv.Itoa(total-1)
	if Redact(last) != Mask {
		t.Fatal("最近登记的秘密应该被打码")
	}
}

func TestErrsUsesRedact(t *testing.T) {
	fake := "FAKE_SECRET_errs_detail_01"
	RegisterRedact(fake)
	e := errs.New(errs.CoreInternal, "", "").WithDetail("value=" + fake)
	if strings.Contains(e.Error(), fake) {
		t.Fatalf("errs 的 Error() 里出现了秘密：%s", e.Error())
	}
}

func TestNewKey(t *testing.T) {
	if _, err := NewKey(make([]byte, KeySize)); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{0, 16, 31, 33} {
		if _, err := NewKey(make([]byte, n)); !errs.Is(err, errs.SecretKeyInvalid) {
			t.Fatalf("%d 字节应该被拒绝：%v", n, err)
		}
	}
}

func TestEncryptDecrypt(t *testing.T) {
	raw, err := RandomBytes(KeySize)
	if err != nil {
		t.Fatal(err)
	}
	k, err := NewKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	plain := "FAKE_SECRET_encrypt_me_01"
	a, err := k.Encrypt(plain)
	if err != nil {
		t.Fatal(err)
	}
	b, err := k.Encrypt(plain)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(a, "v1:") {
		t.Fatalf("加密结果应该带版本前缀：%q", a)
	}
	if a == b {
		t.Fatal("同样的明文两次加密结果相同，说明随机数没有每次更换")
	}
	if strings.Contains(a, plain) {
		t.Fatal("加密结果里能看到明文")
	}
	got, err := k.Decrypt(a)
	if err != nil || got != plain {
		t.Fatalf("解密结果不对：%q %v", got, err)
	}
	if Redact("x "+plain) != "x ******" {
		t.Fatal("加密过的明文应该自动登记打码")
	}
	empty, err := k.Encrypt("")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := k.Decrypt(empty); err != nil || got != "" {
		t.Fatalf("空文字加解密不对：%q %v", got, err)
	}
}

func TestDecryptFailures(t *testing.T) {
	raw, _ := RandomBytes(KeySize)
	k, _ := NewKey(raw)
	other, _ := NewKey(make([]byte, KeySize))
	plain := "FAKE_SECRET_decrypt_fail_01"
	enc, err := k.Encrypt(plain)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		enc  string
	}{
		{"没有前缀", strings.TrimPrefix(enc, "v1:")},
		{"前缀不认识", "v9:" + strings.TrimPrefix(enc, "v1:")},
		{"不是 base64", "v1:!!!"},
		{"太短", "v1:AAAA"},
		{"被改动", enc[:len(enc)-2] + flip(enc[len(enc)-2:])},
	}
	for _, c := range cases {
		_, err := k.Decrypt(c.enc)
		if !errs.Is(err, errs.SecretDecryptFailed) {
			t.Fatalf("%s：应该返回 secret.decrypt_failed，实际 %v", c.name, err)
		}
		if strings.Contains(err.Error(), plain) || strings.Contains(err.Error(), c.enc) {
			t.Fatalf("%s：错误里出现了明文或密文：%v", c.name, err)
		}
	}
	if _, err := other.Decrypt(enc); !errs.Is(err, errs.SecretDecryptFailed) {
		t.Fatalf("换了钥匙应该解不开：%v", err)
	}
	var nilKey *Key
	if _, err := nilKey.Encrypt("x"); !errs.Is(err, errs.SecretKeyInvalid) {
		t.Fatalf("空钥匙加密应该报错：%v", err)
	}
	if _, err := nilKey.Decrypt(enc); !errs.Is(err, errs.SecretKeyInvalid) {
		t.Fatalf("空钥匙解密应该报错：%v", err)
	}
}

// flip 把 base64 文字的字符换成另一个合法字符，模拟数据被改动。
func flip(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c == 'A' {
			b[i] = 'B'
		} else {
			b[i] = 'A'
		}
	}
	return string(b)
}

func TestEncryptRandomFailure(t *testing.T) {
	k, _ := NewKey(make([]byte, KeySize))
	restore := failRandom(t)
	defer restore()
	if _, err := k.Encrypt("FAKE_SECRET_x_random"); !errs.Is(err, errs.SecretEncryptFailed) {
		t.Fatalf("随机数失败时应该返回 secret.encrypt_failed：%v", err)
	}
}

// failRandom 让随机数来源暂时失败，返回恢复函数。
func failRandom(t *testing.T) func() {
	t.Helper()
	saved := randRead
	randRead = func([]byte) (int, error) { return 0, errors.New("随机数设备坏了") }
	return func() { randRead = saved }
}

func TestLoadOrCreateCreatesOnce(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "master.key")
	k1, err := LoadOrCreate(path, createExclusive)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) != KeySize {
		t.Fatalf("master.key 应该是 32 字节：%d %v", len(data), err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("master.key 权限应该是 0600，实际 %o", info.Mode().Perm())
		}
	}
	enc, err := k1.Encrypt("FAKE_SECRET_load_twice")
	if err != nil {
		t.Fatal(err)
	}
	k2, err := LoadOrCreate(path, func(string, []byte, fs.FileMode) error {
		t.Fatal("文件已存在时不应该再创建")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := k2.Decrypt(enc); err != nil || got != "FAKE_SECRET_load_twice" {
		t.Fatalf("第二次读到的钥匙应该和第一次相同：%q %v", got, err)
	}
	again, _ := os.ReadFile(path)
	if string(again) != string(data) {
		t.Fatal("master.key 被改动了")
	}
}

func TestLoadOrCreateNeverOverwritesBadKey(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string][]byte{"空文件": {}, "太短": make([]byte, 5), "太长": make([]byte, 40)} {
		path := filepath.Join(dir, "master-"+strconv.Itoa(len(content))+".key")
		if err := createExclusive(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := LoadOrCreate(path, func(string, []byte, fs.FileMode) error {
			t.Fatalf("%s：长度不对时绝不能重新生成", name)
			return nil
		})
		if !errs.Is(err, errs.SecretKeyInvalid) {
			t.Fatalf("%s：应该返回 secret.key_invalid，实际 %v", name, err)
		}
		after, _ := os.ReadFile(path)
		if string(after) != string(content) {
			t.Fatalf("%s：坏的 master.key 被改动了", name)
		}
	}
}

func TestLoadOrCreateUnreadable(t *testing.T) {
	dir := t.TempDir()
	// 路径是一个目录：读不出来，必须报错而不是重新生成。
	_, err := LoadOrCreate(dir, createExclusive)
	if !errs.Is(err, errs.SecretKeyInvalid) {
		t.Fatalf("读不出来时应该返回 secret.key_invalid：%v", err)
	}
}

func TestLoadOrCreateRace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "master.key")
	winner := make([]byte, KeySize)
	for i := range winner {
		winner[i] = byte(i + 1)
	}
	// 模拟另一个进程抢先创建：轮到本进程创建时，文件已经被别人写好了。
	k, err := LoadOrCreate(path, func(p string, _ []byte, perm fs.FileMode) error {
		if err := createExclusive(p, winner, perm); err != nil {
			return err
		}
		return createExclusive(p, []byte("loser"), perm)
	})
	if err != nil {
		t.Fatal(err)
	}
	want, _ := NewKey(winner)
	enc, _ := want.Encrypt("FAKE_SECRET_race_value")
	if got, err := k.Decrypt(enc); err != nil || got != "FAKE_SECRET_race_value" {
		t.Fatalf("应该改用抢先创建的那一份钥匙：%q %v", got, err)
	}
}

func TestLoadOrCreateErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "master.key")
	if _, err := LoadOrCreate(path, nil); !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("没有创建方法时应该报错：%v", err)
	}
	_, err := LoadOrCreate(path, func(string, []byte, fs.FileMode) error { return errors.New("磁盘满了") })
	if !errs.Is(err, errs.SecretKeyWriteFailed) {
		t.Fatalf("创建失败时应该返回 secret.key_write_failed：%v", err)
	}
	_, err = LoadOrCreate(path, func(string, []byte, fs.FileMode) error { return fs.ErrExist })
	if !errs.Is(err, errs.SecretKeyInvalid) {
		t.Fatalf("说已存在却读不出来时应该返回 secret.key_invalid：%v", err)
	}
	restore := failRandom(t)
	defer restore()
	if _, err := LoadOrCreate(path, createExclusive); !errs.Is(err, errs.SecretRandomFailed) {
		t.Fatalf("随机数失败时应该返回 secret.random_failed：%v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("随机数失败时不应该留下 master.key")
	}
}

func TestHashAndVerify(t *testing.T) {
	ctx := context.Background()
	pw := "FAKE_SECRET_password_01"
	h, err := HashPassword(ctx, pw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("保存格式不对：%q", h)
	}
	if strings.Contains(h, pw) {
		t.Fatal("保存的结果里能看到密码原文")
	}
	ok, err := VerifyPassword(ctx, h, pw)
	if err != nil || !ok {
		t.Fatalf("正确密码应该通过：%v %v", ok, err)
	}
	ok, err = VerifyPassword(ctx, h, "FAKE_SECRET_password_02")
	if err != nil || ok {
		t.Fatalf("错误密码不应该通过：%v %v", ok, err)
	}
	h2, _ := HashPassword(ctx, pw)
	if h2 == h {
		t.Fatal("同一个密码两次保存结果相同，说明盐没有随机")
	}
	ok, err = VerifyPassword(ctx, h, strings.Repeat("x", maxPasswordLen+1))
	if err != nil || ok {
		t.Fatalf("超长密码应该直接判为不通过：%v %v", ok, err)
	}
}

func TestVerifyOldParameters(t *testing.T) {
	// 用另一组参数保存的旧密码，换了默认参数以后仍然要能验证。
	pw := "FAKE_SECRET_old_params"
	salt := []byte("0123456789abcdef")
	old := argonParams{memory: 8192, time: 3, threads: 2, salt: salt}
	old.hash = argonIDKey([]byte(pw), salt, old.time, old.memory, old.threads, 24)
	encoded := encodeHash(old)
	if !strings.HasPrefix(encoded, "$argon2id$v=19$m=8192,t=3,p=2$") {
		t.Fatalf("编码不对：%q", encoded)
	}
	ok, err := VerifyPassword(context.Background(), encoded, pw)
	if err != nil || !ok {
		t.Fatalf("旧参数的密码应该能验证：%v %v", ok, err)
	}
}

func TestHashPasswordErrors(t *testing.T) {
	ctx := context.Background()
	if _, err := HashPassword(ctx, ""); !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("空密码应该被拒绝：%v", err)
	}
	if _, err := HashPassword(ctx, strings.Repeat("x", maxPasswordLen+1)); !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("超长密码应该被拒绝：%v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := HashPassword(canceled, "FAKE_SECRET_cancel"); !errs.Is(err, errs.CoreCanceled) {
		t.Fatalf("已取消时应该返回 core.canceled：%v", err)
	}
	restore := failRandom(t)
	defer restore()
	if _, err := HashPassword(ctx, "FAKE_SECRET_norand"); !errs.Is(err, errs.SecretRandomFailed) {
		t.Fatalf("随机数失败时应该报错：%v", err)
	}
}

func TestParseHashRejectsBadInput(t *testing.T) {
	good, err := HashPassword(context.Background(), "FAKE_SECRET_parse")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(good, "$")
	salt, hash := parts[4], parts[5]
	bad := []string{
		"",
		"plain",
		"$argon2i$v=19$m=19456,t=2,p=1$" + salt + "$" + hash,
		"$argon2id$v=16$m=19456,t=2,p=1$" + salt + "$" + hash,
		"$argon2id$v=19$m=19456,t=2$" + salt + "$" + hash,
		"$argon2id$v=19$t=2,m=19456,p=1$" + salt + "$" + hash,
		"$argon2id$v=19$m=19456,t=2,p1$" + salt + "$" + hash,
		"$argon2id$v=19$m=999999,t=2,p=1$" + salt + "$" + hash,
		"$argon2id$v=19$m=19456,t=0,p=1$" + salt + "$" + hash,
		"$argon2id$v=19$m=19456,t=2,p=9$" + salt + "$" + hash,
		"$argon2id$v=19$m=x,t=2,p=1$" + salt + "$" + hash,
		"$argon2id$v=19$m=16,t=2,p=4$" + salt + "$" + hash,
		"$argon2id$v=19$m=19456,t=2,p=1$!!$" + hash,
		"$argon2id$v=19$m=19456,t=2,p=1$AAAA$" + hash,
		"$argon2id$v=19$m=19456,t=2,p=1$" + salt + "$!!",
		"$argon2id$v=19$m=19456,t=2,p=1$" + salt + "$AAAA",
		"x$argon2id$v=19$m=19456,t=2,p=1$" + salt + "$" + hash,
	}
	for _, b := range bad {
		ok, err := VerifyPassword(context.Background(), b, "FAKE_SECRET_parse")
		if ok || !errs.Is(err, errs.SecretHashInvalid) {
			t.Fatalf("%q 应该返回 secret.hash_invalid：%v %v", b, ok, err)
		}
		if b != "" && strings.Contains(err.Error(), b) {
			t.Fatalf("错误里不应该带原字符串：%v", err)
		}
	}
}

func TestAtMostTwoConcurrent(t *testing.T) {
	saved := argonIDKey
	var active, peak int32
	argonIDKey = func(pw, salt []byte, tm, mem uint32, th uint8, n uint32) []byte {
		now := atomic.AddInt32(&active, 1)
		for {
			p := atomic.LoadInt32(&peak)
			if now <= p || atomic.CompareAndSwapInt32(&peak, p, now) {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
		atomic.AddInt32(&active, -1)
		return make([]byte, n)
	}
	defer func() { argonIDKey = saved }()

	encoded := encodeHash(argonParams{memory: ArgonMemory, time: ArgonTime, threads: ArgonThreads, salt: make([]byte, 16), hash: make([]byte, 32)})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := VerifyPassword(context.Background(), encoded, "FAKE_SECRET_concurrent")
			if err != nil || !ok {
				t.Errorf("验证结果不对：%v %v", ok, err)
			}
		}()
	}
	wg.Wait()
	if peak != MaxConcurrentHash {
		t.Fatalf("同时验证的个数峰值应该是 %d，实际 %d", MaxConcurrentHash, peak)
	}
}

func TestQueueRespectsContext(t *testing.T) {
	// 把两个座位都占上，第三个请求只能排队；排队时超时应该返回 core.canceled。
	for i := 0; i < MaxConcurrentHash; i++ {
		hashSlots <- struct{}{}
	}
	defer func() {
		for i := 0; i < MaxConcurrentHash; i++ {
			releaseSlot()
		}
	}()
	h := encodeHash(argonParams{memory: ArgonMemory, time: ArgonTime, threads: ArgonThreads, salt: make([]byte, 16), hash: make([]byte, 32)})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	ok, err := VerifyPassword(ctx, h, "FAKE_SECRET_queue")
	if ok || !errs.Is(err, errs.CoreCanceled) {
		t.Fatalf("排队超时应该返回 core.canceled：%v %v", ok, err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("排队没有响应取消")
	}
}

// 计算中途出了意外（panic）时也必须让出座位，否则座位越来越少，最后所有登录都会卡住。
func TestSlotReleasedOnPanic(t *testing.T) {
	saved := argonIDKey
	defer func() { argonIDKey = saved }()
	argonIDKey = func([]byte, []byte, uint32, uint32, uint8, uint32) []byte {
		panic("模拟计算中途出错")
	}
	encoded := encodeHash(argonParams{memory: ArgonMemory, time: ArgonTime, threads: ArgonThreads, salt: make([]byte, 16), hash: make([]byte, 32)})
	// 万一座位没让出，第 3 次会一直排队；设上时限，排队超时就不会 panic，下面的检查会报出来。
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for i := 0; i < MaxConcurrentHash+1; i++ {
		mustPanic(t, func() { _, _ = HashPassword(ctx, "FAKE_SECRET_panic_hash") })
		mustPanic(t, func() { _, _ = VerifyPassword(ctx, encoded, "FAKE_SECRET_panic_verify") })
	}
	if n := len(hashSlots); n != 0 {
		t.Fatalf("panic 以后座位应该全部让出，实际还占着 %d 个", n)
	}
}

// mustPanic 执行 f，并确认它确实 panic 了。
func mustPanic(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatal("这里应该 panic，实际没有")
		}
	}()
	f()
}

func TestRandom(t *testing.T) {
	id, err := RandomID()
	if err != nil || len(id) != 32 || strings.Trim(id, "0123456789abcdef") != "" {
		t.Fatalf("随机标识应该是 32 位十六进制：%q %v", id, err)
	}
	id2, _ := RandomID()
	if id == id2 {
		t.Fatal("两次随机标识相同")
	}
	seg, err := RandomPathSegment()
	if err != nil || len(seg) != 16 {
		t.Fatalf("随机路径段应该是 16 位：%q %v", seg, err)
	}
	pw, err := RandomPassword(0)
	if err != nil || len(pw) != DefaultPasswordLength {
		t.Fatalf("默认随机密码应该是 16 位：%q %v", pw, err)
	}
	long, err := RandomPassword(500)
	if err != nil || len(long) != 500 {
		t.Fatalf("长随机密码生成不对：%d %v", len(long), err)
	}
	if strings.ContainsAny(long, "0O1lI") {
		t.Fatal("随机密码里出现了容易看错的字符")
	}
	for _, c := range long {
		if !strings.ContainsRune(readableChars, c) {
			t.Fatalf("随机密码里出现了字符表以外的字符：%q", c)
		}
	}
	if Redact(pw) != Mask {
		t.Fatal("生成的随机密码应该登记打码")
	}
}

func TestRandomErrors(t *testing.T) {
	for _, n := range []int{0, -1, maxRandomLen + 1} {
		if _, err := RandomBytes(n); !errs.Is(err, errs.CoreInvalidArgument) {
			t.Fatalf("长度 %d 应该被拒绝：%v", n, err)
		}
	}
	if _, err := RandomHex(0); !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("RandomHex(0) 应该被拒绝：%v", err)
	}
	if _, err := RandomPassword(maxRandomLen + 1); !errs.Is(err, errs.CoreInvalidArgument) {
		t.Fatalf("超长随机密码应该被拒绝：%v", err)
	}
	restore := failRandom(t)
	defer restore()
	if _, err := RandomBytes(8); !errs.Is(err, errs.SecretRandomFailed) {
		t.Fatalf("随机数失败时应该报错：%v", err)
	}
	if _, err := RandomPassword(8); !errs.Is(err, errs.SecretRandomFailed) {
		t.Fatalf("随机数失败时应该报错：%v", err)
	}
}
