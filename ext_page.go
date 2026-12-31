package extpw

import (
	"fmt"
	"math/rand"
	"strings"
	"sync/atomic"
	"time"

	dgctx "github.com/darwinOrg/go-common/context"
	dgerr "github.com/darwinOrg/go-common/enums/error"
	"github.com/darwinOrg/go-common/utils"
	dglogger "github.com/darwinOrg/go-logger"
	"github.com/mxschmitt/playwright-go"
)

var (
	defaultTimeoutMillis = 20_000.0
)

type ExtPage struct {
	playwright.Page
	extBC     *ExtBrowserContext
	locked    bool
	suspended atomic.Bool // 跨 goroutine 读写，用原子类型避免 data race
}

func NewDebugExtPage(ctx *dgctx.DgContext, extPwOpt *ExtPlaywrightOption) (*ExtPage, error) {
	extBC, err := NewDebugExtBrowserContext(ctx, extPwOpt)
	if err != nil {
		return nil, err
	}

	return extBC.GetOrNewExtPage(ctx)
}

func ConnectDebugExtPage(ctx *dgctx.DgContext, extPwOpt *ExtPlaywrightOption) (*ExtPage, error) {
	extBC, err := ConnectDebugExtBrowserContext(ctx, extPwOpt)
	if err != nil {
		return nil, err
	}

	return extBC.GetOrNewExtPage(ctx)
}

func ConnectNewDebugExtPage(ctx *dgctx.DgContext, extPwOpt *ExtPlaywrightOption) (*ExtPage, error) {
	extBC, err := ConnectDebugExtBrowserContext(ctx, extPwOpt)
	if err != nil {
		return nil, err
	}

	return extBC.NewExtPage(ctx)
}

func (p *ExtPage) NewExtPage(ctx *dgctx.DgContext) (*ExtPage, error) {
	return p.extBC.NewExtPage(ctx)
}

func (p *ExtPage) ExpectExtPage(ctx *dgctx.DgContext, cb func() error) (*ExtPage, error) {
	p.CheckSuspend(ctx)

	page, err := p.extBC.ExpectPage(cb)
	if err != nil {
		dglogger.Errorf(ctx, "Page.ExpectExtPage error: %v", err)
		if page != nil {
			_ = page.Close()
		}
		return nil, err
	}

	return p.extBC.BuildExtPage(page), nil
}

func (p *ExtPage) ExtContext() *ExtBrowserContext {
	return p.extBC
}

func (p *ExtPage) Release() {
	p.extBC.pw.Lock()
	defer p.extBC.pw.Unlock()

	for _, extPage := range p.extBC.extPages {
		if extPage == p {
			extPage.locked = false
			break
		}
	}
}

func (p *ExtPage) Close(ctx *dgctx.DgContext) error {
	err := p.Page.Close()
	if err != nil {
		dglogger.Errorf(ctx, "Page.Close error: %v | url: %s", err, p.URL())
		return err
	}
	return nil
}

func (p *ExtPage) CloseAll(ctx *dgctx.DgContext) error {
	if err := p.Close(ctx); err != nil {
		return err
	}

	p.extBC.Close()
	return nil
}

func (p *ExtPage) ReNewPageByError(ctx *dgctx.DgContext, err error) {
	if strings.Contains(err.Error(), "target closed") {
		_ = p.Close(ctx)
		_ = utils.Retry(3, time.Second, func() error {
			newPage, ne := p.extBC.NewPage()
			if ne != nil {
				return ne
			}
			p.Page = newPage
			return nil
		})
	}
}

func (p *ExtPage) NavigateWithLoadedState(ctx *dgctx.DgContext, url string) (retErr error) {
	defer func() {
		if r := recover(); r != nil {
			dglogger.Errorf(ctx, "Page.Goto url[%s] panic: %v", url, r)
			// 命名返回：recover 后必须设置错误，否则调用方拿到 nil 误以为成功。
			retErr = fmt.Errorf("panic recovered: %v", r)
		}
	}()

	p.CheckSuspend(ctx)
	err := p.Navigate(ctx, url, playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateLoad,
	})
	if err != nil {
		dglogger.Errorf(ctx, "Page.WaitUntilStateLoad error: %v | url: %s", err, url)
		return err
	}
	return nil
}

func (p *ExtPage) Navigate(ctx *dgctx.DgContext, url string, options ...playwright.PageGotoOptions) (retErr error) {
	defer func() {
		if r := recover(); r != nil {
			dglogger.Errorf(ctx, "Page.Goto url[%s] panic: %v", url, r)
			// 命名返回：recover 后必须设置错误，否则调用方拿到 nil 误以为成功。
			retErr = fmt.Errorf("panic recovered: %v", r)
		}
	}()

	p.CheckSuspend(ctx)
	_, err := p.Goto(url, options...)
	if err != nil {
		dglogger.Errorf(ctx, "Page.Goto url[%s] error: %v", url, err)
		p.ReNewPageByError(ctx, err)
		return err
	}
	return nil
}

func (p *ExtPage) ReloadWithLoadedState(ctx *dgctx.DgContext) (retErr error) {
	defer func() {
		if r := recover(); r != nil {
			dglogger.Errorf(ctx, "Reload[%s] panic: %v", p.URL(), r)
			// 命名返回：recover 后必须设置错误，否则调用方拿到 nil 误以为成功。
			retErr = fmt.Errorf("panic recovered: %v", r)
		}
	}()

	p.CheckSuspend(ctx)
	_, err := p.Reload(playwright.PageReloadOptions{
		WaitUntil: playwright.WaitUntilStateLoad,
	})
	if err != nil {
		dglogger.Errorf(ctx, "Page.Reload url[%s] error: %v", p.URL(), err)
		p.ReNewPageByError(ctx, err)
		return err
	}
	return nil
}

func (p *ExtPage) WaitForLoadStateLoad(ctx *dgctx.DgContext) (retErr error) {
	defer func() {
		if r := recover(); r != nil {
			dglogger.Errorf(ctx, "WaitForLoadStateLoad[%s] panic: %v", p.URL(), r)
			// 命名返回：recover 后必须设置错误，否则调用方拿到 nil 误以为成功。
			retErr = fmt.Errorf("panic recovered: %v", r)
		}
	}()

	err := p.WaitForLoadState(playwright.PageWaitForLoadStateOptions{
		State: playwright.LoadStateLoad,
	})
	if err != nil {
		dglogger.Errorf(ctx, "Page.WaitForLoadStateLoad error: %v", err)
		p.ReNewPageByError(ctx, err)
		return err
	}
	return nil
}

func (p *ExtPage) WaitForNetworkIdle(ctx *dgctx.DgContext) (retErr error) {
	defer func() {
		if r := recover(); r != nil {
			dglogger.Errorf(ctx, "WaitForNetworkIdle[%s] panic: %v", p.URL(), r)
			// 命名返回：recover 后必须设置错误，否则调用方拿到 nil 误以为成功。
			retErr = fmt.Errorf("panic recovered: %v", r)
		}
	}()

	err := p.WaitForLoadState(playwright.PageWaitForLoadStateOptions{
		State: playwright.LoadStateNetworkidle,
	})
	if err != nil {
		dglogger.Errorf(ctx, "Page.WaitForNetworkIdle error: %v", err)
		p.ReNewPageByError(ctx, err)
		return err
	}
	return nil
}

func (p *ExtPage) WaitForDomContentLoaded(ctx *dgctx.DgContext) (retErr error) {
	defer func() {
		if r := recover(); r != nil {
			dglogger.Errorf(ctx, "WaitForDomContentLoaded[%s] panic: %v", p.URL(), r)
			// 命名返回：recover 后必须设置错误，否则调用方拿到 nil 误以为成功。
			retErr = fmt.Errorf("panic recovered: %v", r)
		}
	}()

	err := p.WaitForLoadState(playwright.PageWaitForLoadStateOptions{
		State: playwright.LoadStateDomcontentloaded,
	})
	if err != nil {
		dglogger.Errorf(ctx, "Page.WaitForLoadStateLoad error: %v", err)
		p.ReNewPageByError(ctx, err)
		return err
	}
	return err
}

func (p *ExtPage) WaitForSelectorStateVisible(ctx *dgctx.DgContext, selector string) (retErr error) {
	defer func() {
		if r := recover(); r != nil {
			dglogger.Errorf(ctx, "WaitForSelectorStateVisible[%s] panic: %v", selector, r)
			// 命名返回：recover 后必须设置错误，否则调用方拿到 nil 误以为成功。
			retErr = fmt.Errorf("panic recovered: %v", r)
		}
	}()

	_, err := p.WaitForSelector(selector, playwright.PageWaitForSelectorOptions{
		State:   playwright.WaitForSelectorStateVisible,
		Timeout: playwright.Float(defaultTimeoutMillis),
	})
	if err != nil {
		dglogger.Errorf(ctx, "Page.WaitForSelector error: %v", err)
		return err
	}

	return nil
}

func (p *ExtPage) RandomWaitShort(ctx *dgctx.DgContext) {
	p.RandomWaitRange(ctx, 100, 1_000)
}

func (p *ExtPage) RandomWaitMiddle(ctx *dgctx.DgContext) {
	p.RandomWaitRange(ctx, 3_000, 6_000)
}

func (p *ExtPage) RandomWaitLong(ctx *dgctx.DgContext) {
	p.RandomWaitRange(ctx, 10_000, 20_000)
}

func (p *ExtPage) RandomWaitRange(ctx *dgctx.DgContext, min, max int) {
	milli := time.Duration(rand.Intn(max-min) + min)
	dglogger.Infof(ctx, "等待 %d 毫秒", milli)
	time.Sleep(time.Millisecond * milli)
}

func (p *ExtPage) ExpectResponseText(ctx *dgctx.DgContext, urlOrPredicate string, cb func() error) (_ string, retErr error) {
	defer func() {
		if r := recover(); r != nil {
			dglogger.Errorf(ctx, "ExpectResponseText[%s] panic: %v", urlOrPredicate, r)
			// 命名返回：recover 后必须设置错误，否则调用方拿到 nil 误以为成功。
			retErr = fmt.Errorf("panic recovered: %v", r)
		}
	}()

	p.CheckSuspend(ctx)
	response, err := p.ExpectResponse(urlOrPredicate, cb, playwright.PageExpectResponseOptions{
		Timeout: &defaultTimeoutMillis,
	})
	if err != nil {
		dglogger.Errorf(ctx, "Page.ExpectResponseText error: %v", err)
		return "", err
	}
	if !response.Ok() {
		return "", dgerr.SYSTEM_ERROR
	}

	text, err := response.Text()
	if err != nil {
		dglogger.Errorf(ctx, "get response text error: %v", err)
		return "", err
	}
	if text == "" {
		dglogger.Errorf(ctx, "get response text empty: %s", urlOrPredicate)
		return "", dgerr.SYSTEM_ERROR
	}

	return text, nil
}

func (p *ExtPage) HtmlContent(ctx *dgctx.DgContext) string {
	content, err := p.Content()
	if err != nil {
		dglogger.Errorf(ctx, "Page.Content error: %v", err)
	}

	return content
}

func (p *ExtPage) ExtLocator(selector string) *ExtLocator {
	return &ExtLocator{
		extPage:  p,
		Locator:  p.Locator(selector),
		selector: selector,
	}
}

func (p *ExtPage) MustInnerText(ctx *dgctx.DgContext, selector string) string {
	locator := p.ExtLocator(selector)

	return locator.MustInnerText(ctx)
}

func (p *ExtPage) MustTextContent(ctx *dgctx.DgContext, selector string) string {
	locator := p.ExtLocator(selector)

	return locator.MustTextContent(ctx)
}

func (p *ExtPage) Exists(ctx *dgctx.DgContext, selector string) bool {
	return p.ExtLocator(selector).Exists(ctx)
}

func (p *ExtPage) Click(ctx *dgctx.DgContext, selector string) (retErr error) {
	defer func() {
		if r := recover(); r != nil {
			dglogger.Errorf(ctx, "Click[%s] panic: %v", selector, r)
			// 命名返回：recover 后必须设置错误，否则调用方拿到 nil 误以为成功。
			retErr = fmt.Errorf("panic recovered: %v", r)
		}
	}()

	p.CheckSuspend(ctx)
	locator := p.ExtLocator(selector)
	if locator.Exists(ctx) {
		err := locator.Click()
		if err != nil {
			dglogger.Errorf(ctx, "Page.Click[%s] error: %v", selector, err)
			return err
		}
	}

	return nil
}

func (p *ExtPage) ExecuteScript(ctx *dgctx.DgContext, expression string, args ...any) (any, error) {
	p.CheckSuspend(ctx)
	val, err := p.Page.Evaluate(expression, args...)
	if err != nil {
		dglogger.Errorf(ctx, "Page.Evaluate[%s] error: %v", expression, err)
		return nil, err
	}

	return val, nil
}

func (p *ExtPage) Suspend() {
	p.suspended.Store(true)
}

func (p *ExtPage) Continue() {
	p.suspended.Store(false)
}

func (p *ExtPage) CheckSuspend(ctx *dgctx.DgContext) {
	for p.suspended.Load() {
		// ctx 取消/超时时退出，避免永久阻塞泄漏 goroutine
		if done := innerDone(ctx); done != nil {
			select {
			case <-done:
				return
			default:
			}
		}
		p.RandomWaitMiddle(ctx)
	}
}

// innerDone 返回 DgContext 内部 context 的 Done 通道；未设置内部 context 时返回 nil。
func innerDone(ctx *dgctx.DgContext) <-chan struct{} {
	if ctx == nil {
		return nil
	}
	inner := ctx.GetInnerContext()
	if inner == nil {
		return nil
	}
	return inner.Done()
}
