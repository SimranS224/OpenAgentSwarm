import { BANNER } from "@/lib/banner";
import { BannerView } from "./BannerView";
import { bannerCss } from "./styles";

/** The operator's notice under the header (lib/banner.ts), and its styles hoisted once into the head; nothing at all
 * while none is set. */
export function Banner() {
  if (!BANNER) return null;
  return (
    <>
      <style href={`site-banner-${BANNER.id}`} precedence="medium">
        {bannerCss(BANNER.id)}
      </style>
      <BannerView banner={BANNER} />
    </>
  );
}
